package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPct(t *testing.T) {
	t.Parallel()
	ten := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}

	tests := []struct {
		name   string
		sorted []float64
		p      float64
		want   float64
	}{
		{name: "no samples", sorted: nil, p: 50, want: 0},
		{name: "one sample is every percentile", sorted: []float64{7}, p: 95, want: 7},
		{name: "median rounds down", sorted: ten, p: 50, want: 5},
		{name: "p95 of ten", sorted: ten, p: 95, want: 9},
		{name: "p100 is the max", sorted: ten, p: 100, want: 10},
		{name: "p0 is the min", sorted: ten, p: 0, want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.InDelta(t, tt.want, pct(tt.sorted, tt.p), 0)
		})
	}
}
