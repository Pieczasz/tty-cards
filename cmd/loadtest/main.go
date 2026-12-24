// Command loadtest opens concurrent SSH sessions, some playing Crazy Eights, and reports latency percentiles.
package main

import (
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

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	r := &runner{cfg: cfg, results: &results{}}
	release := make(chan struct{})
	var clients sync.WaitGroup
	started := time.Now()
	if r.rampUp(&clients, release, stop) {
		hold(cfg.hold, time.Since(started), stop)
	}
	close(release)
	clients.Wait()
	r.results.report(cfg, time.Since(started))
}

type runner struct {
	cfg     config
	results *results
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

func (r *runner) rampUp(clients *sync.WaitGroup, release <-chan struct{}, stop <-chan os.Signal) (completed bool) {
	gap := time.Duration(0)
	if r.cfg.sessions > 1 {
		gap = r.cfg.ramp / time.Duration(r.cfg.sessions-1)
	}
	for i, role := range planRoles(r.cfg.sessions, r.cfg.playFraction, r.cfg.tableSize, r.cfg.pace) {
		select {
		case <-stop:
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

func hold(duration, rampTook time.Duration, stop <-chan os.Signal) {
	fmt.Fprintf(os.Stderr, "ramp complete in %v; holding %v\n", rampTook.Round(time.Millisecond), duration)
	select {
	case <-stop:
		fmt.Fprintln(os.Stderr, "interrupted during hold")
	case <-time.After(duration):
	}
}
