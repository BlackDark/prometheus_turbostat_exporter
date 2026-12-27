package main

import (
	"blackdark/turbostat-exporter/internal"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"golang.org/x/sync/singleflight"
)

var (
	Version                   = "development"
	defaultSleepTimer         = 5 * time.Second
	isCommandCat              = false
	isBackgroundMode          = true
	backgroundCollectInterval = 60 * time.Second
	basicAuthUsername         string
	basicAuthPassword         string
	basicAuthEnabled          = false
	listenAddr                = "0.0.0.0:9101"
	turbostatGracePeriod      = 10 * time.Second
)

func main() {
	flagVersion := flag.Bool("version", false, "prints the version")
	flag.Parse()
	if *flagVersion {
		fmt.Println(Version)
		os.Exit(0)
	}

	log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})
	zerolog.SetGlobalLevel(zerolog.InfoLevel)

	exporter := internal.NewTurbostatExporter()
	prometheus.MustRegister(exporter)

	startServer(context.TODO(), createUpdateFunc(exporter))
}

func createUpdateFunc(exporter *internal.TurbostatExporter) func(time.Duration) {
	return func(sleepDuration time.Duration) {
		rows, err := collectRows(sleepDuration)
		if err != nil {
			log.Error().Err(err).Msg("Failed to collect turbostat metrics")
			exporter.Fail()
			return
		}
		exporter.Update(rows, time.Now())
	}
}

func collectRows(sleepDuration time.Duration) ([]internal.TurbostatRow, error) {
	content, err := executeProgram(sleepDuration)
	if err != nil {
		return nil, err
	}

	headers, rows, err := internal.ParseTurbostatOutput(content)
	if err != nil {
		return nil, fmt.Errorf("parse turbostat output: %w", err)
	}
	log.Debug().Msgf("Found %d headers, %d data lines", len(headers), len(rows))
	log.Debug().Msgf("Headers: %s", headers)

	// A parser caches the row layout of its first input, so one truncated output
	// must not decide how later collections are read.
	parsedRows := internal.NewTurbostatParser().ParseRowsSimple(headers, rows)

	var extractedCategories strings.Builder
	extractedCategories.WriteString("Categories found - ")
	for _, cat := range []string{"package", "core", "cpu", "total"} {
		catRows := parsedRows[cat]
		fmt.Fprintf(&extractedCategories, "%s: %d, ", cat, len(catRows))
	}

	log.Debug().Msgf("%s", extractedCategories.String())

	allRows := make([]internal.TurbostatRow, 0)
	for _, v := range parsedRows {
		for _, r := range v {
			allRows = append(allRows, *r)
		}
	}
	if !slices.ContainsFunc(allRows, hasMeasurement) {
		return nil, errors.New("parse turbostat output: no measurements")
	}
	return allRows, nil
}

func hasMeasurement(row internal.TurbostatRow) bool {
	return len(row.Other) > 0 || len(row.OtherPercent) > 0
}

// newMetricsHandler runs collect before serving. Requests that arrive while a
// collection is running wait for it instead of starting their own.
func newMetricsHandler(collect func(), metrics http.Handler) http.HandlerFunc {
	var inflight singleflight.Group
	return func(w http.ResponseWriter, r *http.Request) {
		if collect != nil {
			_, _, _ = inflight.Do("", func() (any, error) {
				collect()
				return nil, nil
			})
		}
		metrics.ServeHTTP(w, r)
	}
}

func startServer(ctx context.Context, updateFunc func(time.Duration)) {
	fmt.Println("Prometheus turbostat exporter - created by BlackDark (https://github.com/BlackDark/prometheus_turbostat_exporter)")
	parseConfiguration()

	updateFunc(0)

	if isBackgroundMode {
		log.Debug().Msgf("Starting ticker")
		ticker := time.NewTicker(backgroundCollectInterval)

		go func() {
			updateFunc(defaultSleepTimer)
			for {
				select {
				case <-ticker.C:
					log.Debug().Msgf("Ticker update")
					updateFunc(defaultSleepTimer)
				case <-ctx.Done():
					log.Debug().Msgf("Stop background updater")
					ticker.Stop()
					return
				}
			}
		}()
	}

	var collectOnRequest func()
	if !isBackgroundMode {
		collectOnRequest = func() { updateFunc(defaultSleepTimer) }
	}
	metricsHandler := newMetricsHandler(collectOnRequest, promhttp.Handler())

	if basicAuthEnabled {
		metricsHandler = internal.BasicAuth(metricsHandler, basicAuthUsername, basicAuthPassword)
	}

	http.Handle("/metrics", metricsHandler)
	log.Info().Msgf("Starting server on %s", listenAddr)
	server := &http.Server{
		Addr:              listenAddr,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       10 * time.Second,
		// In non-background mode each request runs turbostat synchronously for
		// defaultSleepTimer, so the write deadline must cover that plus overhead.
		WriteTimeout: defaultSleepTimer + 30*time.Second,
	}
	log.Fatal().Err(server.ListenAndServe()).Msg("")
}

func executeProgram(collectTime time.Duration) (string, error) {
	if isCommandCat {
		content, err := os.ReadFile("data/sandy-bridge.tsv")
		if err != nil {
			return "", err
		}
		return string(content), nil
	}

	timeout := collectTime + turbostatGracePeriod
	// The child has its own process group, so a terminal's Ctrl-C does not reach
	// it: catch the signal while it runs and let the cancellation kill the group.
	interrupted, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	ctx, cancel := context.WithTimeout(interrupted, timeout)

	// Use /bin/sh -c to run turbostat as a child of the shell, not Go
	turbostatCmd := fmt.Sprintf("turbostat --quiet sleep %d", int(collectTime/time.Second))
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", turbostatCmd)
	log.Trace().Msgf("Executing command: %s", turbostatCmd)

	// Killing only the shell would leave turbostat running, so kill the group.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second

	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	err := cmd.Run()
	wasInterrupted, timedOut := interrupted.Err() != nil, ctx.Err() != nil
	cancel()
	stop()
	if wasInterrupted {
		os.Exit(0)
	}
	if timedOut {
		return "", fmt.Errorf("turbostat did not finish within %s", timeout)
	}
	if err != nil {
		return "", fmt.Errorf("run turbostat: %w: %s", err, strings.TrimSpace(out.String()))
	}

	return out.String(), nil
}

func parseConfiguration() {
	if err := godotenv.Load(); err != nil {
		if os.IsNotExist(err) {
			log.Debug().Msg("No .env file found, relying on process environment")
		} else {
			log.Warn().Err(err).Msg("Failed to load .env file, relying on process environment")
		}
	}

	if val, ok := os.LookupEnv("TURBOSTAT_EXPORTER_LOG_LEVEL"); ok {
		level, err := zerolog.ParseLevel(val)
		if err != nil {
			fmt.Printf("Invalid log level provided %s. Setting default to INFO", val)
		} else {
			zerolog.SetGlobalLevel(level)
		}
	}

	if val, ok := os.LookupEnv("TURBOSTAT_EXPORTER_DEFAULT_COLLECT_SECONDS"); ok {
		if convertVal, err := strconv.Atoi(val); err == nil && convertVal > 0 {
			defaultSleepTimer = time.Duration(convertVal) * time.Second
		} else {
			log.Warn().Msgf("TURBOSTAT_EXPORTER_DEFAULT_COLLECT_SECONDS must be a positive integer. Using default: %s", defaultSleepTimer)
		}
	}

	log.Info().Msgf("Configured turbostat collecting time of %s", defaultSleepTimer)

	if val, ok := os.LookupEnv("TURBOSTAT_EXPORTER_DEBUG_CAT_EXEC"); ok {
		if convertVal, err := strconv.ParseBool(val); err == nil {
			isCommandCat = convertVal
		}

		if isCommandCat {
			log.Info().Msgf("Running in testing 'cat' mode. Will not execute turbostat.")
		}
	}

	if val, ok := os.LookupEnv("TURBOSTAT_COLLECT_IN_BACKGROUND"); ok {
		if convertVal, err := strconv.ParseBool(val); err == nil {
			isBackgroundMode = convertVal
		}
	}

	if val, ok := os.LookupEnv("TURBOSTAT_COLLECT_IN_BACKGROUND_INTERVAL"); ok {
		if convertVal, err := strconv.Atoi(val); err == nil && convertVal > 0 {
			backgroundCollectInterval = time.Duration(convertVal) * time.Second
		} else {
			log.Warn().Msgf("TURBOSTAT_COLLECT_IN_BACKGROUND_INTERVAL must be a positive integer. Using default: %s", backgroundCollectInterval)
		}
	}

	if isBackgroundMode {
		log.Info().Msgf("Running collector in background with interval %s.", backgroundCollectInterval)
	} else {
		log.Info().Msgf("Running collector in active mode (on request will execute turbostat)")
	}

	if val, ok := os.LookupEnv("TURBOSTAT_BASIC_AUTH_ENABLED"); ok {
		if convertVal, err := strconv.ParseBool(val); err == nil {
			basicAuthEnabled = convertVal
		}
	}

	if basicAuthEnabled {
		if val, ok := os.LookupEnv("TURBOSTAT_BASIC_AUTH_USERNAME"); ok {
			basicAuthUsername = val
		} else {
			log.Fatal().Msg("BasicAuth enabled but could not read username.")
			panic("Please correct your config.")
		}

		if val, ok := os.LookupEnv("TURBOSTAT_BASIC_AUTH_PASSWORD"); ok {
			basicAuthPassword = val
		} else {
			log.Fatal().Msg("BasicAuth enabled but could not read password.")
			panic("Please correct your config.")
		}

		log.Info().Msg("Enabled basic auth")
	}

	if val, ok := os.LookupEnv("TURBOSTAT_LISTEN_ADDR"); ok {
		listenAddr = val
	}
}
