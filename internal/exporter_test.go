package internal

import (
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

func TestScrapeNeverSeesPartialUpdate(t *testing.T) {
	var rows []TurbostatRow
	for _, categoryRows := range parseFixture(t, "../data/prox.tsv") {
		for _, row := range categoryRows {
			rows = append(rows, *row)
		}
	}

	exporter := NewTurbostatExporter()
	registry := prometheus.NewRegistry()
	registry.MustRegister(exporter)
	countSeries := func() int {
		families, err := registry.Gather()
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, family := range families {
			n += len(family.GetMetric())
		}
		return n
	}

	exporter.Update(rows, time.Unix(1, 0))
	want := countSeries()

	var wg sync.WaitGroup
	wg.Go(func() {
		for range 200 {
			exporter.Update(rows, time.Unix(2, 0))
		}
	})
	for range 200 {
		if got := countSeries(); got != want {
			t.Errorf("saw %d series, want %d", got, want)
			break
		}
	}
	wg.Wait()
}
