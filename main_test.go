package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"blackdark/turbostat-exporter/internal"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const lastSuccessMetric = "turbostat_last_success_timestamp_seconds"

// fakeTurbostat puts a `turbostat` script on PATH; the returned function
// replaces what it does.
func fakeTurbostat(t *testing.T) func(script string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func(script string) {
		t.Helper()
		//nolint:gosec // the test executes this script
		if err := os.WriteFile(filepath.Join(dir, "turbostat"), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func printFixture(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs("data/prox.tsv")
	if err != nil {
		t.Fatal(err)
	}
	// turbostat writes its table to stderr.
	return "cat '" + path + "' >&2"
}

func newScraper(t *testing.T) func() string {
	t.Helper()
	exporter := internal.NewTurbostatExporter()
	registry := prometheus.NewRegistry()
	registry.MustRegister(exporter)
	update := createUpdateFunc(exporter)
	handler := newMetricsHandler(
		func() { update(time.Second) },
		promhttp.HandlerFor(registry, promhttp.HandlerOpts{}),
	)
	return func() string {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		if recorder.Code != http.StatusOK {
			t.Errorf("status %d: %s", recorder.Code, recorder.Body)
		}
		return recorder.Body.String()
	}
}

func sample(body, name string) string {
	match := regexp.MustCompile(`(?m)^` + name + ` (\S+)$`).FindStringSubmatch(body)
	if match == nil {
		return ""
	}
	return match[1]
}

func assertFailed(t *testing.T, body string) {
	t.Helper()
	if got := sample(body, "turbostat_collect_success"); got != "0" {
		t.Errorf("turbostat_collect_success = %q, want 0", got)
	}
	if strings.Contains(body, "turbostat_cpus{") {
		t.Error("turbostat series served after a failed collection")
	}
}

func TestScrapeReportsCollectionFailures(t *testing.T) {
	failures := map[string]string{
		"non-zero exit": "echo 'no access to msr' >&2; exit 1",
		"no header":     "echo garbage",
		"header only":   "printf 'Core\\tCPU\\tAvg_MHz\\n'",
		"no numbers":    "printf 'Core\\tCPU\\tAvg_MHz\\n-\\t-\\tinvalid\\n'",
	}
	for name, script := range failures {
		t.Run(name, func(t *testing.T) {
			setTurbostat := fakeTurbostat(t)
			scrape := newScraper(t)

			setTurbostat(printFixture(t))
			body := scrape()
			lastSuccess := sample(body, lastSuccessMetric)
			if sample(body, "turbostat_collect_success") != "1" || lastSuccess == "" || lastSuccess == "0" {
				t.Fatalf("unexpected status after success:\n%s", body)
			}
			if !strings.Contains(body, "turbostat_cpus{") {
				t.Fatal("expected cpu series")
			}

			setTurbostat(script)
			body = scrape()
			assertFailed(t, body)
			if got := sample(body, lastSuccessMetric); got != lastSuccess {
				t.Errorf("last success changed from %s to %s", lastSuccess, got)
			}

			setTurbostat(printFixture(t))
			if body = scrape(); sample(body, "turbostat_collect_success") != "1" {
				t.Errorf("did not recover:\n%s", body)
			}
		})
	}
}

func TestScrapeSurvivesOutputWithOnlyTheSummaryLine(t *testing.T) {
	fakeTurbostat(t)("printf 'Core\\tCPU\\tAvg_MHz\\n-\\t-\\t125\\n'")

	body := newScraper(t)()

	if !strings.Contains(body, `turbostat_total{type="avg_mhz"} 125`) {
		t.Errorf("expected the total series:\n%s", body)
	}
}

func TestScrapeTimesOutHangingTurbostat(t *testing.T) {
	previous := turbostatGracePeriod
	turbostatGracePeriod = 0
	t.Cleanup(func() { turbostatGracePeriod = previous })
	marker := filepath.Join(t.TempDir(), "survived")
	fakeTurbostat(t)("sleep 2; touch '" + marker + "'")

	start := time.Now()
	body := newScraper(t)()

	assertFailed(t, body)
	if elapsed := time.Since(start); elapsed >= 2*time.Second {
		t.Errorf("scrape took %s", elapsed)
	}
	time.Sleep(1500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Error("turbostat kept running after the timeout")
	}
}

func TestConcurrentScrapesShareOneCollection(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	fakeTurbostat(t)("echo x >> '" + calls + "'; sleep 1; " + printFixture(t))
	scrape := newScraper(t)

	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if body := scrape(); !strings.Contains(body, "turbostat_cpus{") {
				t.Error("expected cpu series in every response")
			}
		})
	}
	wg.Wait()

	content, err := os.ReadFile(calls) //nolint:gosec // test temp file
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(content), "x"); got != 1 {
		t.Errorf("turbostat ran %d times, want 1", got)
	}
}

func TestScrapeRecoversFromTruncatedFirstOutput(t *testing.T) {
	setTurbostat := fakeTurbostat(t)
	scrape := newScraper(t)

	setTurbostat("printf 'Core\\tCPU\\tAvg_MHz\\n-\\t-\\t125\\n0\\t0\\t80\\n'")
	scrape()
	setTurbostat(printFixture(t))

	if body := scrape(); !strings.Contains(body, "turbostat_cores{") {
		t.Errorf("core series missing after a truncated first output:\n%s", body)
	}
}

func TestInterruptStopsExporterAndTurbostat(t *testing.T) {
	if os.Getenv("COLLECT_UNTIL_INTERRUPTED") == "1" {
		_, _ = executeProgram(10 * time.Second)
		os.Exit(1)
	}
	dir := t.TempDir()
	started, survived := filepath.Join(dir, "started"), filepath.Join(dir, "survived")
	fakeTurbostat(t)("touch '" + started + "'; sleep 2; touch '" + survived + "'")
	//nolint:gosec // re-runs this test binary
	exporter := exec.Command(os.Args[0], "-test.run=^TestInterruptStopsExporterAndTurbostat$")
	exporter.Env = append(os.Environ(), "COLLECT_UNTIL_INTERRUPTED=1")
	if err := exporter.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = exporter.Process.Kill()
			t.Fatal("turbostat did not start")
		}
	}

	if err := exporter.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}

	if err := exporter.Wait(); err != nil {
		t.Errorf("exporter did not exit cleanly: %v", err)
	}
	time.Sleep(2500 * time.Millisecond)
	if _, err := os.Stat(survived); err == nil {
		t.Error("turbostat kept running after the interrupt")
	}
}
