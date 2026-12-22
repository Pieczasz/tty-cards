package finale

import "math"

const (
	maxFlakes  = 72
	flakeDelay = 0.45
	swayRate   = 4.0
)

type flake struct {
	lane, delay, fall float64
	phase, sway       float64
	glyph, ink        int
	weight            float64
}

func newFlakes(seed uint64, glyphs, inks int) []flake {
	rng := seededRand(seed, flakeStream)
	out := make([]flake, maxFlakes)
	for i := range out {
		out[i] = flake{
			lane: rng.Float64(), delay: rng.Float64() * flakeDelay, fall: 0.35 + rng.Float64()*0.4,
			phase: rng.Float64() * 2 * math.Pi, sway: 0.5 + rng.Float64()*1.5,
			glyph: rng.IntN(glyphs), ink: rng.IntN(inks), weight: rng.Float64(),
		}
	}
	return out
}

func drawConfetti(st *stage) {
	b := st.tl.confetti
	if !b.running(st.t) {
		return
	}
	age, aged := (st.t - b.start).Seconds(), b.progress(st.t)
	limit := density(st.s)
	for _, f := range st.flakes {
		tau := age - f.delay*b.length.Seconds()
		if f.weight >= limit || tau < 0 {
			continue
		}
		x := f.lane*float64(st.s.screen.w-1) + f.sway*math.Sin(f.phase+swayRate*tau)
		y := -1 + f.fall*float64(st.s.screen.h)*tau
		glyph, pen := st.tb.Glyphs[f.glyph%len(st.tb.Glyphs)], st.pn.sparks[f.ink%len(st.pn.sparks)]
		glyph, pen = fading(st.pn, glyph, pen, aged)
		st.c.setIfBlank(round(x), round(y), glyph, pen)
	}
}

func fading(pn pens, glyph, pen string, aged float64) (string, string) {
	switch {
	case aged > 0.85:
		return "·", pn.dim
	case aged > 0.65:
		return glyph, pn.dim
	}
	return glyph, pen
}
