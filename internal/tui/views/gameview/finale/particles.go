package finale

import (
	"math"
	"math/rand/v2"
)

const (
	maxSparks = 44
	maxFlakes = 72

	sparkStream = 0x5eed
	flakeStream = 0xf1a4e

	dimAge  = 0.65
	dustAge = 0.85
	dust    = "·"
)

type particle struct {
	glyph  string
	ink    int
	rarity float64
}

type spark struct {
	angle, speed, life float64
	particle
}

type flake struct {
	lane, delay, fall float64
	phase, sway       float64
	particle
}

func seededRand(seed, stream uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, stream)) //nolint:gosec // G404: decoration replayed from the match seed, not a secret
}

func newParticle(rng *rand.Rand, glyphs []string, inks int) particle {
	ink := rng.IntN(inks)
	return particle{glyph: inItsInk(glyphs, ink), ink: ink, rarity: rng.Float64()}
}

func inItsInk(glyphs []string, ink int) string {
	return glyphs[ink%len(glyphs)]
}

func newSparks(seed uint64, glyphs []string, inks int) []spark {
	const coneFrom, coneTo float64 = 1.08 * math.Pi, 1.92 * math.Pi
	rng := seededRand(seed, sparkStream)
	sparks := make([]spark, maxSparks)
	for i := range sparks {
		sparks[i] = spark{
			angle: coneFrom + rng.Float64()*(coneTo-coneFrom), speed: 11 + rng.Float64()*19, life: 0.65 + rng.Float64()*0.35,
			particle: newParticle(rng, glyphs, inks),
		}
	}
	return sparks
}

func newFlakes(seed uint64, glyphs []string, inks int) []flake {
	rng := seededRand(seed, flakeStream)
	flakes := make([]flake, maxFlakes)
	for i := range flakes {
		flakes[i] = flake{
			lane: rng.Float64(), delay: rng.Float64() * 0.45, fall: 0.35 + rng.Float64()*0.4,
			phase: rng.Float64() * 2 * math.Pi, sway: 0.5 + rng.Float64()*1.5,
			particle: newParticle(rng, glyphs, inks),
		}
	}
	return flakes
}

func (st *stage) crowded(p particle) bool {
	const fullCrowd, smallestShare = 120 * 40, 0.3
	share := min(max(float64(st.width*st.height)/fullCrowd, smallestShare), 1)
	return p.rarity >= share
}

func (st *stage) look(p particle, aged float64) (glyph, pen string) {
	switch {
	case aged > dustAge:
		return dust, st.pens.dim
	case aged > dimAge:
		return p.glyph, st.pens.dim
	}
	return p.glyph, st.pens.particles[p.ink]
}

func (st *stage) drawSparks() {
	if !sparksBeat.running(st.now) {
		return
	}
	age := (st.now - sparksBeat.start).Seconds()
	for _, sp := range st.sparks {
		life := sp.life * sparksBeat.length.Seconds()
		if age < life && !st.crowded(sp.particle) {
			st.drawSpark(sp, age, age/life)
		}
	}
}

func (st *stage) drawSpark(sp spark, age, aged float64) {
	const trailLag = 0.05
	fromX, fromY := st.scene.podium.impactPoint()
	if age > trailLag && aged <= dimAge {
		dx, dy := sp.flownBy(age - trailLag)
		st.canvas.setIfBlank(fromX+dx, fromY+dy, dust, st.pens.dim)
	}
	dx, dy := sp.flownBy(age)
	glyph, pen := st.look(sp.particle, aged)
	st.canvas.setIfBlank(fromX+dx, fromY+dy, glyph, pen)
}

func (sp spark) flownBy(age float64) (dx, dy int) {
	const gravity = 24.0
	x := math.Cos(sp.angle) * sp.speed * cellAspect * age
	y := math.Sin(sp.angle)*sp.speed*age + gravity*age*age/2
	return round(x), round(y)
}

func (st *stage) drawConfetti() {
	const swayRate = 4.0
	if !confettiBeat.running(st.now) {
		return
	}
	age, aged := (st.now - confettiBeat.start).Seconds(), confettiBeat.progress(st.now)
	for _, f := range st.flakes {
		falling := age - f.delay*confettiBeat.length.Seconds()
		if falling < 0 || st.crowded(f.particle) {
			continue
		}
		x := f.lane*float64(st.width-1) + f.sway*math.Sin(f.phase+swayRate*falling)
		y := -1 + f.fall*float64(st.height)*falling
		glyph, pen := st.look(f.particle, aged)
		st.canvas.setIfBlank(round(x), round(y), glyph, pen)
	}
}

func round(v float64) int {
	return int(math.Round(v))
}
