package internal

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

func TestScrapeNeverSeesPartialUpdate(t *testing.T) {
	var first, second []TurbostatRow
	for _, categoryRows := range parseFixture(t, "../data/prox.tsv") {
		for _, row := range categoryRows {
			first = append(first, *row)
			changed := row.CloneWithCategory(row.Category)
			for name := range changed.Other {
				changed.Other[name]++
			}
			for name := range changed.OtherPercent {
				changed.OtherPercent[name]++
			}
			second = append(second, *changed)
		}
	}

	exporter := NewTurbostatExporter()
	registry := prometheus.NewRegistry()
	registry.MustRegister(exporter)
	gather := func() string {
		families, err := registry.Gather()
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(families)
	}

	exporter.Update(second, time.Unix(2, 0))
	wantSecond := gather()
	exporter.Update(first, time.Unix(1, 0))
	wantFirst := gather()
	if wantFirst == wantSecond {
		t.Fatal("the two collections must differ")
	}

	var wg sync.WaitGroup
	wg.Go(func() {
		for range 100 {
			exporter.Update(second, time.Unix(2, 0))
			exporter.Update(first, time.Unix(1, 0))
		}
	})
	for range 200 {
		if got := gather(); got != wantFirst && got != wantSecond {
			t.Error("scrape mixed two collections")
			break
		}
	}
	wg.Wait()
}
