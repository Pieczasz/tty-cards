package main

import (
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type results struct {
	mu        sync.Mutex
	connectMs []float64
	frameMs   []float64
	moveMs    []float64
	frameRate map[string][]float64
	bytes     int64
	ok        int
	moves     int
	unapplied int
	games     int
	errs      map[string]int

	live atomic.Int64
	peak atomic.Int64
}

func (r *results) recordSession(journey string, connect time.Duration, res drainResult, held time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.connectMs = append(r.connectMs, ms(connect))
	if res.firstFrame > 0 {
		r.frameMs = append(r.frameMs, ms(res.firstFrame))
	}
	if held > 0 {
		if r.frameRate == nil {
			r.frameRate = map[string][]float64{}
		}
		r.frameRate[journey] = append(r.frameRate[journey], float64(res.reads)/held.Seconds())
	}
	r.bytes += res.bytes
	r.ok++
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func (r *results) fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.errs == nil {
		r.errs = map[string]int{}
	}
	r.errs[err.Error()]++
}

func (r *results) recordMove(rtt time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.moves++
	r.moveMs = append(r.moveMs, ms(rtt))
}

func (r *results) recordUnappliedMove() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.unapplied++
}

func (r *results) recordGame() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.games++
}

func (r *results) countLive() {
	live := r.live.Add(1)
	for {
		peak := r.peak.Load()
		if live <= peak || r.peak.CompareAndSwap(peak, live) {
			return
		}
	}
}

func (r *results) report(cfg config, elapsed time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.printTotals(cfg, elapsed)
	r.printPercentiles()
	r.printErrors()
	fmt.Println()
}

func (r *results) printTotals(cfg config, elapsed time.Duration) {
	failed := 0
	for _, n := range r.errs {
		failed += n
	}

	fmt.Printf("\n=== loadtest %s journey=%s sessions=%d ===\n", cfg.addr, cfg.journey, cfg.sessions)
	fmt.Printf("wall clock        %v\n", elapsed.Round(time.Millisecond))
	fmt.Printf("succeeded         %d\n", r.ok)
	fmt.Printf("failed            %d\n", failed)
	fmt.Printf("  rate-limited    %d\n", r.errs[errAuthRefused.Error()])
	fmt.Printf("  registration    %d\n", r.errs[errRegistration.Error()]+r.errs[errNameTaken.Error()])
	fmt.Printf("peak concurrent   %d\n", r.peak.Load())
	fmt.Printf("bytes received    %d (%.1f KiB/session)\n", r.bytes, float64(r.bytes)/1024/float64(max(r.ok, 1)))
	fmt.Printf("moves made        %d (%d not applied within %v)\n", r.moves, r.unapplied, settleTimeout)
	fmt.Printf("games completed   %d\n", r.games)
}

type measurement struct {
	name   string
	values []float64
	unit   string
}

func (r *results) measurements() []measurement {
	rows := make([]measurement, 0, 3+len(r.frameRate))
	rows = append(rows,
		measurement{"connect+auth", r.connectMs, "ms"},
		measurement{"time-to-first-frame", r.frameMs, "ms"},
		measurement{"move round-trip", r.moveMs, "ms"},
	)
	for _, journey := range slices.Sorted(maps.Keys(r.frameRate)) {
		rows = append(rows, measurement{"frames/s " + journey, r.frameRate[journey], "/s"})
	}
	return rows
}

func (r *results) printPercentiles() {
	fmt.Printf("\n%-20s %8s %10s %10s %10s\n", "metric", "n", "p50", "p95", "max")
	for _, m := range r.measurements() {
		slices.Sort(m.values)
		fmt.Printf("%-20s %8d %8.1f%-2s %8.1f%-2s %8.1f%-2s\n",
			m.name, len(m.values), pct(m.values, 50), m.unit, pct(m.values, 95), m.unit, pct(m.values, 100), m.unit)
	}
}

func (r *results) printErrors() {
	if len(r.errs) == 0 {
		return
	}
	fmt.Printf("\nerrors:\n")
	for _, msg := range slices.Sorted(maps.Keys(r.errs)) {
		fmt.Printf("  %6d  %s\n", r.errs[msg], msg)
	}
}

func pct(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	i := int(p / 100 * float64(len(sorted)-1))
	return sorted[i]
}
