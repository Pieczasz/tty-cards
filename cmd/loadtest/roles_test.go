package main

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlanRoles_SeatsWholeTablesHostFirst(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		sessions int
		fraction float64
		seats    int
		players  int
	}{
		{name: "nobody plays by default", sessions: 10, fraction: 0, seats: 4, players: 0},
		{name: "a mixed run", sessions: 1000, fraction: 0.4, seats: 4, players: 400},
		{name: "rounded down to whole tables", sessions: 10, fraction: 0.5, seats: 4, players: 4},
		{name: "everyone", sessions: 9, fraction: 1, seats: 3, players: 9},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			roles := planRoles(tt.sessions, tt.fraction, tt.seats, pace{})

			seen := map[*table][]bool{}
			var order []*table
			firstPlayer, lastPlayer := -1, -1
			for i, r := range roles {
				if r.table == nil {
					continue
				}
				if firstPlayer < 0 {
					firstPlayer = i
				}
				lastPlayer = i
				if _, ok := seen[r.table]; !ok {
					order = append(order, r.table)
				}
				seen[r.table] = append(seen[r.table], r.host)
			}
			assert.Len(t, order, tt.players/tt.seats, "tables")
			for _, hosts := range seen {
				require.Len(t, hosts, tt.seats)
				assert.Equal(t, []bool{true}, slices.Compact(hosts[:1]), "the host connects first")
				assert.NotContains(t, hosts[1:], true, "one host per table")
			}
			if tt.players > 0 && tt.players < tt.sessions {
				assert.Greater(t, lastPlayer-firstPlayer, tt.sessions/2, "players are spread through the ramp")
			}
		})
	}
}
