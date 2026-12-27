package internal

import (
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// TurbostatExporter publishes each collection as a whole, so a scrape never
// sees a partly written one.
type TurbostatExporter struct {
	mu      sync.Mutex
	current *snapshot
}

type snapshot struct {
	total           *prometheus.GaugeVec
	totalPercent    *prometheus.GaugeVec
	packages        *prometheus.GaugeVec
	packagesPercent *prometheus.GaugeVec
	cores           *prometheus.GaugeVec
	coresPercent    *prometheus.GaugeVec
	cpus            *prometheus.GaugeVec
	cpusPercent     *prometheus.GaugeVec
	success         prometheus.Gauge
	lastSuccess     prometheus.Gauge
	lastSuccessAt   time.Time
}

func NewTurbostatExporter() *TurbostatExporter {
	return &TurbostatExporter{current: newSnapshot(time.Time{})}
}

func newSnapshot(lastSuccessAt time.Time) *snapshot {
	labelsTotal := []string{"type"}
	labelsPackage := []string{"type", "package"}
	labelsCore := []string{"type", "package", "core"}
	labelsCPU := []string{"type", "package", "core", "cpu"}

	s := &snapshot{
		packages: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "turbostat_packages",
			Help: "Metrics for the whole package",
		}, []string{"package", "type"}),
		cores: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "turbostat_cores",
		}, []string{"package", "core", "type"}),
		cpus: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "turbostat_cpus",
		}, []string{"package", "core", "cpu", "type"}),
		packagesPercent: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "turbostat_packages_percent",
		}, labelsPackage),
		coresPercent: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "turbostat_cores_percent",
		}, labelsCore),
		cpusPercent: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "turbostat_cpus_percent",
		}, labelsCPU),
		totalPercent: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "turbostat_total_percent",
			Help: "Metrics for the whole system in percentages. First line in output.",
		}, labelsTotal),
		total: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "turbostat_total",
			Help: "Metrics for the whole system. First line in output.",
		}, labelsTotal),
		success: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "turbostat_collect_success",
			Help: "Whether the last turbostat collection succeeded.",
		}),
		lastSuccess: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "turbostat_last_success_timestamp_seconds",
			Help: "Unix time of the last successful turbostat collection, 0 if none.",
		}),
		lastSuccessAt: lastSuccessAt,
	}
	if !lastSuccessAt.IsZero() {
		s.lastSuccess.Set(float64(lastSuccessAt.UnixMilli()) / 1000)
	}
	return s
}

func (s *snapshot) collectors() []prometheus.Collector {
	return []prometheus.Collector{
		s.total,
		s.packages,
		s.cores,
		s.cpus,
		s.packagesPercent,
		s.coresPercent,
		s.cpusPercent,
		s.totalPercent,
		s.success,
		s.lastSuccess,
	}
}

func (e *TurbostatExporter) Describe(ch chan<- *prometheus.Desc) {
	for _, c := range newSnapshot(time.Time{}).collectors() {
		c.Describe(ch)
	}
}

func (e *TurbostatExporter) Collect(ch chan<- prometheus.Metric) {
	e.mu.Lock()
	current := e.current
	e.mu.Unlock()

	for _, c := range current.collectors() {
		c.Collect(ch)
	}
}

// Fail drops the turbostat series so that old values are not served as current.
func (e *TurbostatExporter) Fail() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.current = newSnapshot(e.current.lastSuccessAt)
}

func (e *TurbostatExporter) Update(rows []TurbostatRow, at time.Time) {
	next := newSnapshot(at)
	next.success.Set(1)
	for _, row := range rows {
		switch row.Category {
		case "package":
			for t, v := range row.Other {
				next.packages.With(prometheus.Labels{"package": row.Pkg, "type": sanitizeHeader(t)}).Set(v)
			}
			for t, v := range row.OtherPercent {
				next.packagesPercent.With(prometheus.Labels{"package": row.Pkg, "type": sanitizeHeader(t)}).Set(v)
			}
		case "core":
			for t, v := range row.Other {
				next.cores.With(prometheus.Labels{"package": row.Pkg, "core": row.Core, "type": sanitizeHeader(t)}).Set(v)
			}
			for t, v := range row.OtherPercent {
				next.coresPercent.With(prometheus.Labels{"package": row.Pkg, "core": row.Core, "type": sanitizeHeader(t)}).Set(v)
			}
		case "cpu":
			for t, v := range row.Other {
				next.cpus.With(prometheus.Labels{"package": row.Pkg, "core": row.Core, "cpu": row.CPU, "type": sanitizeHeader(t)}).Set(v)
			}
			for t, v := range row.OtherPercent {
				next.cpusPercent.With(prometheus.Labels{"package": row.Pkg, "core": row.Core, "cpu": row.CPU, "type": sanitizeHeader(t)}).Set(v)
			}
		case "total":
			for t, v := range row.Other {
				next.total.With(prometheus.Labels{"type": sanitizeHeader(t)}).Set(v)
			}
			for t, v := range row.OtherPercent {
				next.totalPercent.With(prometheus.Labels{"type": sanitizeHeader(t)}).Set(v)
			}
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.current = next
}
