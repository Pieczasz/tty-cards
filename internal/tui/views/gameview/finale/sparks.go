package finale

import (
	"math"
	"math/rand/v2"
)

const (
	maxSparks    = 44
	gravity      = 24.0
	cellAspect   = 2.1
	trailLag     = 0.05
	fullDensity  = 120 * 40
	minDensity   = 0.3
	ringMaxRows  = 9
	ringMinSteps = 16
)

const (
	sparkStream = 0x5eed
	flakeStream = 0xf1a4e
)

func seededRand(seed, stream uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, stream)) //nolint:gosec // G404: decoration replayed from the match seed, not a secret
}

const (
	coneFrom float64 = 1.08 * math.Pi
	coneTo   float64 = 1.92 * math.Pi
)

type spark struct {
	angle  float64
	speed  float64
	life   float64
	glyph  int
	ink    int
	weight float64
}

func newSparks(seed uint64, glyphs, inks int) []spark {
	rng := seededRand(seed, sparkStream)
	out := make([]spark, maxSparks)
	for i := range out {
		out[i] = spark{
			angle: coneFrom + rng.Float64()*(coneTo-coneFrom), speed: 11 + rng.Float64()*19,
			life: 0.65 + rng.Float64()*0.35, glyph: rng.IntN(glyphs), ink: rng.IntN(inks), weight: rng.Float64(),
		}
	}
	return out
}

func density(s scene) float64 {
	return min(max(float64(s.screen.w*s.screen.h)/fullDensity, minDensity), 1)
}

func drawSparks(st *stage) {
	b := st.tl.sparks
	if !b.running(st.t) {
		return
	}
	limit, age := density(st.s), (st.t - b.start).Seconds()
	for _, sp := range st.sparks {
		life := sp.life * b.length.Seconds()
		if sp.weight >= limit || age >= life {
			continue
		}
		drawSpark(st, sp, age, age/life)
	}
}

func drawSpark(st *stage, sp spark, age, aged float64) {
	fromX, fromY := st.s.podium.impactPoint()
	x, y := flight(sp, fromX, fromY, age)
	glyph, pen := st.tb.Glyphs[sp.glyph%len(st.tb.Glyphs)], st.pn.sparks[sp.ink%len(st.pn.sparks)]
	glyph, pen = fading(st.pn, glyph, pen, aged)
	if age > trailLag && aged <= 0.65 {
		tx, ty := flight(sp, fromX, fromY, age-trailLag)
		st.c.setIfBlank(round(tx), round(ty), "·", st.pn.dim)
	}
	st.c.setIfBlank(round(x), round(y), glyph, pen)
}

func flight(sp spark, fromX, fromY int, age float64) (float64, float64) {
	vx := math.Cos(sp.angle) * sp.speed * cellAspect
	vy := math.Sin(sp.angle) * sp.speed
	return float64(fromX) + vx*age, float64(fromY) + vy*age + gravity*age*age/2
}

func round(v float64) int {
	return int(math.Round(v))
}

func drawRing(st *stage) {
	if !st.tl.ring.running(st.t) || st.s.podium.columns == nil {
		return
	}
	p := st.tl.ring.progress(st.t)
	pen, _ := st.pn.ringFade.at(1 - p)
	x, y := st.s.podium.impactPoint()
	ry := easeOut(p) * float64(min(ringMaxRows, st.s.inner.h/2))
	rx := ry * cellAspect
	steps := max(int(2*math.Pi*rx), ringMinSteps)
	for i := range steps {
		a := 2 * math.Pi * float64(i) / float64(steps)
		st.c.setIfBlank(x+round(rx*math.Cos(a)), y+round(ry*math.Sin(a)), ringGlyph(p), pen)
	}
}

func ringGlyph(p float64) string {
	if p < 0.5 {
		return "•"
	}
	return "·"
}
