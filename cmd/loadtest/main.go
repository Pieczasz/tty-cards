// Command loadtest opens concurrent SSH sessions, some playing Crazy Eights, and reports latency percentiles.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

func main() {
	cfg, err := parseFlags()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	warnIfRampOutpacesAuthLimit(cfg)

	newRunner(cfg).run()
}

type runner struct {
	cfg          config
	results      *results
	setupTimeout time.Duration
	closeTimeout time.Duration
}

func newRunner(cfg config) *runner {
	return &runner{cfg: cfg, results: &results{}, setupTimeout: 30 * time.Second, closeTimeout: 10 * time.Second}
}

func (r *runner) run() {
	started := time.Now()
	interrupted, endOnNextSignal := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	release := make(chan struct{})
	var clients sync.WaitGroup
	if r.rampUp(interrupted, &clients, release) {
		hold(interrupted, r.cfg.hold, time.Since(started))
	}
	endOnNextSignal()
	close(release)
	clients.Wait()
	r.results.report(r.cfg, time.Since(started))
}

func warnIfRampOutpacesAuthLimit(cfg config) {
	rate := float64(cfg.sessions) / max(cfg.ramp.Seconds(), 1e-9)
	if rate <= serverDefaultAuthsPerSec {
		return
	}
	slowestSafeRamp := time.Duration(float64(cfg.sessions)/serverDefaultAuthsPerSec) * time.Second
	fmt.Fprintf(os.Stderr, "note: the ramp opens %.1f sessions/s from one network; a server on the default "+
		"RATE_LIMIT_CONNECTIONS=5 per RATE_LIMIT_WINDOW=1s refuses the excess at auth. Raise it on the server "+
		"under test, or use -ramp %s or longer.\n", rate, slowestSafeRamp)
}

func (r *runner) rampUp(ctx context.Context, clients *sync.WaitGroup, release <-chan struct{}) (completed bool) {
	gap := time.Duration(0)
	if r.cfg.sessions > 1 {
		gap = r.cfg.ramp / time.Duration(r.cfg.sessions-1)
	}
	for i, role := range planRoles(r.cfg.sessions, r.cfg.playFraction, r.cfg.tableSize, r.cfg.pace) {
		select {
		case <-ctx.Done():
			fmt.Fprintln(os.Stderr, "interrupted during ramp")
			return false
		case <-time.After(gap):
		}
		clients.Go(func() {
			r.client(i, role, release)
		})
	}
	return true
}

func hold(ctx context.Context, duration, rampTook time.Duration) {
	fmt.Fprintf(os.Stderr, "ramp complete in %v; holding %v\n", rampTook.Round(time.Millisecond), duration)
	select {
	case <-ctx.Done():
		fmt.Fprintln(os.Stderr, "interrupted during hold")
	case <-time.After(duration):
	}
}
