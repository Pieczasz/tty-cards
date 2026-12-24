package finale

import "math"

const cellAspect = 2.1

func (st *stage) drawRing() {
	if !ringBeat.running(st.now) {
		return
	}
	const maxRadius, minSteps = 9, 16
	progress := ringBeat.progress(st.now)
	radiusY := easeOutQuint(progress) * float64(min(maxRadius, st.scene.inner.h/2))
	radiusX := radiusY * cellAspect

	x, y := st.scene.podium.impactPoint()
	pen, _ := st.pens.ring.at(1 - progress)
	steps := max(int(2*math.Pi*radiusX), minSteps)
	for i := range steps {
		angle := 2 * math.Pi * float64(i) / float64(steps)
		st.canvas.setIfBlank(x+round(radiusX*math.Cos(angle)), y+round(radiusY*math.Sin(angle)), ringGlyph(progress), pen)
	}
}

func ringGlyph(progress float64) string {
	if progress < 0.5 {
		return "•"
	}
	return dust
}
