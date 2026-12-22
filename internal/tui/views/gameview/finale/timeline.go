package finale

import "time"

const frameInterval = 50 * time.Millisecond

type beat struct {
	start, length time.Duration
}

func (b beat) end() time.Duration {
	return b.start + b.length
}

func (b beat) progress(t time.Duration) float64 {
	if t < b.start {
		return 0
	}
	if b.length <= 0 || t >= b.end() {
		return 1
	}
	return float64(t-b.start) / float64(b.length)
}

func (b beat) running(t time.Duration) bool {
	return t >= b.start && t < b.end()
}

type burst struct {
	beat
	from  anchor
	share float64
}

type anchor uint8

const (
	fromTrophy anchor = iota
	fromBannerLeft
	fromBannerRight
)

type timeline struct {
	banner   beat
	subtitle beat
	columns  [podiumSlots]beat
	ring     beat
	sheen    beat
	bursts   []burst
	confetti beat
	rest     beat
	restStep time.Duration
	ratings  beat
	trace    beat
	total    time.Duration
}

const podiumSlots = 3

func ms(n int) time.Duration {
	return time.Duration(n) * time.Millisecond
}

func newTimeline() timeline {
	impact := ms(1350)
	return timeline{
		banner:   beat{0, ms(1100)},
		subtitle: beat{ms(500), ms(200)},
		columns:  [podiumSlots]beat{{ms(400), impact - ms(400)}, {ms(330), ms(800)}, {ms(250), ms(700)}},
		ring:     beat{impact, ms(550)},
		sheen:    beat{ms(1500), ms(450)},
		bursts:   []burst{{beat{impact, ms(1400)}, fromTrophy, 1}},
		confetti: beat{impact + ms(100), ms(1500)},
		rest:     beat{ms(1150), ms(200)},
		restStep: ms(80),
		ratings:  beat{ms(1500), ms(200)},
		trace:    beat{ms(2700), ms(650)},
		total:    ms(3350),
	}
}

func (tl timeline) impact() time.Duration {
	return tl.columns[0].end()
}

func (tl timeline) restRow(i int) beat {
	b := tl.rest
	step := tl.restStep
	for range i {
		b.start += step
		step = max(step-step/8, ms(20))
	}
	return b
}

func (tl timeline) frames() int {
	return int((tl.total + frameInterval - 1) / frameInterval)
}

func easeOutCubic(p float64) float64 {
	q := 1 - p
	return 1 - q*q*q
}

func easeOut(p float64) float64 {
	q := 1 - p
	return 1 - q*q*q*q*q
}

func easeInOut(p float64) float64 {
	if p < 0.5 {
		return 4 * p * p * p
	}
	q := 2 - 2*p
	return 1 - q*q*q/2
}
