package main

import (
	"errors"
	"flag"
	"fmt"
	"time"
)

const termWidth, termHeight = 80, 24

var playerTermSize = termSize{termWidth, termHeight}

type config struct {
	addr, journey, prefix string
	sessions, tableSize   int
	hold, ramp            time.Duration
	playFraction          float64
	pace                  pace
	menuSize              termSize
}

type termSize struct{ cols, rows int }

func (t *termSize) String() string { return fmt.Sprintf("%dx%d", t.cols, t.rows) }

func (t *termSize) Set(v string) error {
	if _, err := fmt.Sscanf(v, "%dx%d", &t.cols, &t.rows); err != nil || t.cols < 20 || t.rows < 10 {
		return fmt.Errorf("want COLSxROWS of at least 20x10, got %q", v)
	}
	return nil
}

const (
	maxPrefixLength          = 11
	thinkCeiling             = 25 * time.Second
	serverDefaultAuthsPerSec = 5.0
)

func parseFlags() (config, error) {
	c := config{menuSize: playerTermSize}
	flag.StringVar(&c.addr, "addr", "127.0.0.1:6969", "server address")
	flag.IntVar(&c.sessions, "sessions", 200, "concurrent sessions to open")
	flag.DurationVar(&c.hold, "hold", 60*time.Second, "how long to hold sessions open after ramp")
	flag.DurationVar(&c.ramp, "ramp", 10*time.Second, "spread connects over this window")
	flag.StringVar(&c.journey, "journey", "menu", "what non-playing sessions do: menu (park in the join-lobby browser) or idle")
	flag.StringVar(&c.prefix, "prefix", "load", "username prefix, <=11 chars of [A-Za-z0-9_]")
	flag.Float64Var(&c.playFraction, "play-fraction", 0, "share of sessions that play Crazy Eights, rounded down to whole tables")
	flag.IntVar(&c.tableSize, "table-size", 4, "seats per table, 2-6")
	flag.DurationVar(&c.pace.thinkMin, "think-min", time.Second, "shortest pause before a move")
	flag.DurationVar(&c.pace.thinkMax, "think-max", 4*time.Second, "longest pause before a move")
	flag.DurationVar(&c.pace.menu, "key-delay", 500*time.Millisecond, "mean pause between menu keys")
	flag.Var(&c.menuSize, "menu-size", "PTY size of non-playing sessions, COLSxROWS")
	flag.Parse()
	return c, c.validate()
}

func (c config) validate() error {
	switch {
	case c.journey != "menu" && c.journey != "idle":
		return fmt.Errorf("unknown journey %q", c.journey)
	case len(c.prefix) > maxPrefixLength:
		return errors.New("prefix must be 11 characters or fewer")
	case c.playFraction < 0 || c.playFraction > 1:
		return errors.New("play-fraction must be between 0 and 1")
	case c.tableSize < 2 || c.tableSize > 6:
		return errors.New("table-size must be between 2 and 6, the Crazy Eights seat range")
	case c.pace.thinkMin > c.pace.thinkMax:
		return errors.New("think-min must not exceed think-max")
	case c.pace.thinkMax >= thinkCeiling:
		return errors.New("think-max must stay under the server's 30s turn clock")
	}
	return nil
}
