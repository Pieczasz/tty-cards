package finale

import "time"

const (
	ms            = time.Millisecond
	frameInterval = 50 * ms
	impact        = 1350 * ms
	duration      = 3350 * ms
	lastFrame     = int(duration / frameInterval)
)

type beat struct {
	start, length time.Duration
}

var (
	bannerBeat   = beat{0, 1100 * ms}
	columnBeats  = [podiumSlots]beat{{400 * ms, impact - 400*ms}, {330 * ms, 800 * ms}, {250 * ms, 700 * ms}}
	subtitleBeat = beat{500 * ms, 200 * ms}
	restBeat     = beat{1150 * ms, 200 * ms}
	flipBeat     = beat{impact - 100*ms, 250 * ms}
	flashBeat    = beat{impact, 150 * ms}
	ringBeat     = beat{impact, 550 * ms}
	sparksBeat   = beat{impact, 1400 * ms}
	confettiBeat = beat{impact + 100*ms, 1500 * ms}
	sheenBeat    = beat{1500 * ms, 450 * ms}
	borderBeat   = beat{2700 * ms, 650 * ms}
)

func (b beat) end() time.Duration {
	return b.start + b.length
}

func (b beat) progress(now time.Duration) float64 {
	switch {
	case now < b.start:
		return 0
	case now >= b.end():
		return 1
	}
	return float64(now-b.start) / float64(b.length)
}

func (b beat) running(now time.Duration) bool {
	return now >= b.start && now < b.end()
}

func restRowBeat(row int) beat {
	b, delay := restBeat, 80*ms
	for range row {
		b.start += delay
		delay -= delay / 8
	}
	return b
}

func easeOutCubic(p float64) float64 {
	q := 1 - p
	return 1 - q*q*q
}

func easeOutQuint(p float64) float64 {
	q := 1 - p
	return 1 - q*q*q*q*q
}

func easeInOutCubic(p float64) float64 {
	if p < 0.5 {
		return 4 * p * p * p
	}
	q := 2 - 2*p
	return 1 - q*q*q/2
}
