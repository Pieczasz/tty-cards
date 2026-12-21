package elo

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

const floatNoise = 1e-9

func TestClampRating(t *testing.T) {
	t.Parallel()
	assert.InDelta(t, DefaultRating, clampRating(math.NaN()), floatNoise, "NaN is treated as unrated")
	assert.InDelta(t, MinRating, clampRating(-50), floatNoise)
	assert.InDelta(t, MinRating, clampRating(0), floatNoise)
	assert.InDelta(t, maxRating, clampRating(9000), floatNoise)
	assert.InDelta(t, 1500.0, clampRating(1500), floatNoise)
	assert.Equal(t, uint32(100), ToUint32(-1))
	assert.Equal(t, uint32(4000), ToUint32(99999))
}

func TestCalculate_ConservesRatingAtTheBounds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		players []Player
	}{
		{
			name:    "loser already on the floor",
			players: []Player{{ID: "winner", Rating: 1500}, {ID: "loser", Rating: MinRating}},
		},
		{
			name:    "winner already on the ceiling",
			players: []Player{{ID: "winner", Rating: maxRating}, {ID: "loser", Rating: 1500}},
		},
		{
			name:    "both within a few points of the ceiling",
			players: []Player{{ID: "winner", Rating: maxRating - 5}, {ID: "loser", Rating: maxRating - 5}},
		},
		{
			name: "a whole field pinned to the floor",
			players: []Player{
				{ID: "p1", Rating: MinRating}, {ID: "p2", Rating: MinRating}, {ID: "p3", Rating: MinRating + 3},
			},
		},
		{
			name: "a whole field pinned to the ceiling",
			players: []Player{
				{ID: "p1", Rating: maxRating - 1}, {ID: "p2", Rating: maxRating}, {ID: "p3", Rating: maxRating - 2},
			},
		},
		{
			name: "an ordinary mid-table field",
			players: []Player{
				{ID: "p1", Rating: 1800}, {ID: "p2", Rating: 1500}, {ID: "p3", Rating: 1200}, {ID: "p4", Rating: 900},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Calculate(tt.players, nil)

			var before, after float64
			for _, p := range tt.players {
				before += p.Rating
				assert.GreaterOrEqual(t, got[p.ID], MinRating, "%s fell through the floor", p.ID)
				assert.LessOrEqual(t, got[p.ID], maxRating, "%s broke the ceiling", p.ID)
				after += got[p.ID]
			}
			assert.InDelta(t, before, after, floatNoise, "the table's total rating must not change")
		})
	}
}

func TestCalculate_FlooredLoserPaysNothing(t *testing.T) {
	t.Parallel()
	got := Calculate([]Player{{ID: "winner", Rating: 2000}, {ID: "loser", Rating: MinRating}}, nil)

	assert.InDelta(t, 2000.0, got["winner"], floatNoise, "there is no rating to take")
	assert.InDelta(t, MinRating, got["loser"], floatNoise)
}

func TestCalculate_CappedWinnerBurnsNothing(t *testing.T) {
	t.Parallel()
	got := Calculate([]Player{{ID: "winner", Rating: maxRating}, {ID: "loser", Rating: 1500}}, nil)

	assert.InDelta(t, maxRating, got["winner"], floatNoise)
	assert.InDelta(t, 1500.0, got["loser"], floatNoise, "nobody gained it, so nobody loses it")
}

func TestCalculate_DrawMovesRatingTowardsTheUnderdog(t *testing.T) {
	t.Parallel()
	got := Calculate([]Player{
		{ID: "favourite", Rating: 1900, Place: 1},
		{ID: "underdog", Rating: 1300, Place: 1},
	}, nil)

	assert.Less(t, got["favourite"], 1900.0, "a draw is a bad day for the favourite")
	assert.Greater(t, got["underdog"], 1300.0)
	assert.InDelta(t, 3200.0, got["favourite"]+got["underdog"], floatNoise, "a draw is still zero-sum")
}

func TestExpectedScore(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		ratingA  float64
		ratingB  float64
		expected float64
	}{
		{"Equal ratings", 1500, 1500, 0.5},
		{"A much higher", 1900, 1500, 0.9090909091},
		{"B much higher", 1500, 1900, 0.0909090909},
		{"Underdog by 200", 1400, 1600, 0.2402530734},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.InDelta(t, tt.expected, expectedScore(tt.ratingA, tt.ratingB), 1e-4)
		})
	}
}

func TestCalculate_UnderdogWinIsTextbookElo(t *testing.T) {
	t.Parallel()
	got := Calculate([]Player{{ID: "winner", Rating: 1400}, {ID: "loser", Rating: 1600}}, nil)

	assert.InDelta(t, 1424.3119, got["winner"], 1e-3)
	assert.InDelta(t, 1575.6881, got["loser"], 1e-3)
}

func TestCalculate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		players  []Player
		settled  SettledPairs
		expected map[string]float64
	}{
		{
			name:     "0 players",
			players:  []Player{},
			expected: map[string]float64{},
		},
		{
			name:     "1 player",
			players:  []Player{{ID: "p1", Rating: 1500}},
			expected: map[string]float64{"p1": 1500},
		},
		{
			name:     "1 player off the scale is brought onto it",
			players:  []Player{{ID: "p1", Rating: 9000}},
			expected: map[string]float64{"p1": maxRating},
		},
		{
			name:     "2 players equal rating",
			players:  []Player{{ID: "p1", Rating: 1500}, {ID: "p2", Rating: 1500}},
			expected: map[string]float64{"p1": 1516, "p2": 1484},
		},
		{
			name:     "zero places are a strict order, not a draw",
			players:  []Player{{ID: "p1", Rating: 1500, Place: 0}, {ID: "p2", Rating: 1500, Place: 0}},
			expected: map[string]float64{"p1": 1516, "p2": 1484},
		},
		{
			name:     "a rating that is not a number plays as unrated",
			players:  []Player{{ID: "p1", Rating: math.NaN()}, {ID: "p2", Rating: 1500}},
			expected: map[string]float64{"p1": 1516, "p2": 1484},
		},
		{
			name:     "Max Rating Cap",
			players:  []Player{{ID: "p1", Rating: 3995}, {ID: "p2", Rating: 1500}},
			expected: map[string]float64{"p1": 3995.0, "p2": 1500.0},
		},
		{
			name:     "Max Rating Cap Reachable",
			players:  []Player{{ID: "p1", Rating: 3995}, {ID: "p2", Rating: 3995}},
			expected: map[string]float64{"p1": 4000.0, "p2": 3990.0},
		},
		{
			name:     "an even draw moves nobody",
			players:  []Player{{ID: "p1", Rating: 1500, Place: 1}, {ID: "p2", Rating: 1500, Place: 1}},
			expected: map[string]float64{"p1": 1500.0, "p2": 1500.0},
		},
		{
			name: "the winner is paid by every seat below, and the tied seats exchange nothing",
			players: []Player{
				{ID: "p1", Rating: 1500, Place: 1}, {ID: "p2", Rating: 1500, Place: 2}, {ID: "p3", Rating: 1500, Place: 2},
			},
			expected: map[string]float64{"p1": 1516.0, "p2": 1492.0, "p3": 1492.0},
		},
		{
			name: "every pair is compared, not only neighbours",
			players: []Player{
				{ID: "p1", Rating: 1800}, {ID: "p2", Rating: 1500}, {ID: "p3", Rating: 1200}, {ID: "p4", Rating: 900},
			},
			expected: map[string]float64{"p1": 1801.9971, "p2": 1500.3270, "p3": 1199.6730, "p4": 898.0029},
		},
		{
			name: "two leavers exchange nothing and each pays the seat that stayed",
			players: []Player{
				{ID: "stayed", Rating: 1500, Place: 1},
				{ID: "high", Rating: 1800, Place: 2, Left: true},
				{ID: "low", Rating: 1500, Place: 2, Left: true},
			},
			expected: map[string]float64{"stayed": 1521.5843, "high": 1786.4157, "low": 1492.0},
		},
		{
			name: "a leaver ranked above a seat that stayed is not paid for it",
			players: []Player{
				{ID: "left", Rating: 1500, Place: 1, Left: true},
				{ID: "stayed", Rating: 1500, Place: 2},
			},
			expected: map[string]float64{"left": 1500.0, "stayed": 1484.0},
		},
		{
			name: "a settled pair exchanges nothing and the stranger is rated against both",
			players: []Player{
				{ID: "stranger", Rating: 1500}, {ID: "p", Rating: 1800}, {ID: "q", Rating: 1400},
			},
			settled:  func(earlier, later int) bool { return earlier == 1 && later == 2 },
			expected: map[string]float64{"stranger": 1519.3433, "p": 1786.4157, "q": 1394.2410},
		},
		{
			name: "the same table with no settled pair",
			players: []Player{
				{ID: "stranger", Rating: 1500}, {ID: "p", Rating: 1800}, {ID: "q", Rating: 1400},
			},
			expected: map[string]float64{"stranger": 1519.3433, "p": 1787.8702, "q": 1392.7865},
		},
		{
			name: "a provisional seat is unpaid for per pair, not per table",
			players: []Player{
				{ID: "a", Rating: 1500}, {ID: "new", Rating: 1450, Provisional: true},
				{ID: "c", Rating: 1300}, {ID: "d", Rating: 1100},
			},
			expected: map[string]float64{"a": 1503.5324, "new": 1449.8479, "c": 1296.8361, "d": 1095.2125},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Calculate(tt.players, tt.settled)
			require.Len(t, got, len(tt.expected))
			for id, expectedRating := range tt.expected {
				assert.InDelta(t, expectedRating, got[id], 1e-4, id)
			}
		})
	}
}

func TestCalculate_AnEvenFieldSpreadsEvenlyBetweenPlusAndMinusSixteen(t *testing.T) {
	t.Parallel()
	for seats := 2; seats <= 10; seats++ {
		players := make([]Player, seats)
		for i := range players {
			players[i] = Player{ID: strconv.Itoa(i), Rating: 1500}
		}

		got := Calculate(players, nil)

		step := kFactor / float64(seats-1)
		for i, p := range players {
			assert.InDelta(t, 1516-float64(i)*step, got[p.ID], floatNoise, "seat %d of %d", i+1, seats)
		}
	}
}

func TestCalculate_SettledPairsAreAskedAboutInputPositionsEarlierFirst(t *testing.T) {
	t.Parallel()
	players := []Player{
		{ID: "weak", Rating: 1300, Place: 1},
		{ID: "strong", Rating: 1700, Place: 1},
		{ID: "last", Rating: 1500, Place: 2},
	}
	var asked [][2]int

	Calculate(players, func(earlier, later int) bool {
		asked = append(asked, [2]int{earlier, later})
		return false
	})

	assert.ElementsMatch(t, [][2]int{{0, 1}, {0, 2}, {1, 2}}, asked)
}

func TestCalculate_TiesAreOrderIndependent(t *testing.T) {
	t.Parallel()

	forward := []Player{
		{ID: "a", Rating: 1600, Place: 1},
		{ID: "b", Rating: 1500, Place: 1},
		{ID: "c", Rating: 1400, Place: 1},
	}
	shuffled := []Player{forward[0], forward[2], forward[1]}

	got, other := Calculate(forward, nil), Calculate(shuffled, nil)

	var net float64
	for _, p := range forward {
		assert.InDelta(t, got[p.ID], other[p.ID], floatNoise, p.ID)
		net += got[p.ID] - p.Rating
	}
	assert.InDelta(t, 0.0, net, floatNoise, "a reordered draw must still only transfer rating")
}

func TestCalculate_DuplicateIDsCollapseIntoOneResult(t *testing.T) {
	t.Parallel()
	got := Calculate([]Player{
		{ID: "dup", Rating: 1500, Place: 1},
		{ID: "other", Rating: 1500, Place: 2},
		{ID: "dup", Rating: 1500, Place: 3},
	}, nil)

	assert.Len(t, got, 2)
	assert.Contains(t, got, "dup")
	assert.Contains(t, got, "other")
}

func TestCalculate_ProvisionalIsUnpaidPerPairNotPerTable(t *testing.T) {
	t.Parallel()

	t.Run("established winner gains nothing from a provisional loser", func(t *testing.T) {
		t.Parallel()
		out := Calculate([]Player{{ID: "vet", Rating: 1500}, {ID: "new", Rating: 1500, Provisional: true}}, nil)
		assert.InDelta(t, 1500, out["vet"], floatNoise)
		assert.Less(t, out["new"], 1500.0, "the fresh account still converges")
	})

	t.Run("established loser still pays a provisional winner", func(t *testing.T) {
		t.Parallel()
		out := Calculate([]Player{{ID: "new", Rating: 1500, Provisional: true}, {ID: "vet", Rating: 1500}}, nil)
		assert.Less(t, out["vet"], 1500.0, "a loss to an alt is not free")
		assert.Greater(t, out["new"], 1500.0)
	})

	t.Run("two provisionals play each other normally", func(t *testing.T) {
		t.Parallel()
		out := Calculate([]Player{
			{ID: "p", Rating: 1500, Provisional: true},
			{ID: "q", Rating: 1500, Provisional: true},
		}, nil)
		assert.Greater(t, out["p"], 1500.0)
		assert.Less(t, out["q"], 1500.0)
	})
}

func BenchmarkCalculate(b *testing.B) {
	for _, n := range []int{2, 6, 9} {
		b.Run(fmt.Sprintf("players=%d", n), func(b *testing.B) {
			players := make([]Player, 0, n)
			for i := range n {
				players = append(players, Player{ID: strconv.Itoa(i), Rating: DefaultRating + float64(i*25)})
			}
			b.ReportAllocs()
			for b.Loop() {
				_ = Calculate(players, nil)
			}
		})
	}
}

func FuzzToUint32(f *testing.F) {
	f.Add(1500.0)
	f.Add(math.NaN())
	f.Add(math.Inf(1))
	f.Add(math.Inf(-1))
	f.Add(math.Copysign(0, -1))

	f.Fuzz(func(t *testing.T, rating float64) {
		got := ToUint32(rating)
		assert.GreaterOrEqual(t, got, uint32(MinRating))
		assert.LessOrEqual(t, got, uint32(maxRating))
	})
}

func strictField(t *rapid.T, minRating, maxRating float64) []Player {
	players := make([]Player, rapid.IntRange(2, 10).Draw(t, "seats"))
	for i := range players {
		players[i] = Player{
			ID:          fmt.Sprintf("p%d", i),
			Rating:      rapid.Float64Range(minRating, maxRating).Draw(t, "rating"),
			Place:       i + 1,
			Provisional: rapid.Bool().Draw(t, "provisional"),
			Left:        rapid.Bool().Draw(t, "left"),
		}
	}
	return players
}

func fieldWithTies(t *rapid.T) []Player {
	players := strictField(t, MinRating, maxRating)
	for i := 1; i < len(players); i++ {
		if rapid.Bool().Draw(t, "tied with the seat above") {
			players[i].Place = players[i-1].Place
		}
	}
	return players
}

func establishedStayers(players []Player) []Player {
	for i := range players {
		players[i].Provisional, players[i].Left = false, false
	}
	return players
}

func drawnSettledPairs(t *rapid.T) SettledPairs {
	chosen := rapid.Uint64().Draw(t, "settled pairs")
	return func(earlier, later int) bool { return chosen>>((earlier*10+later)%64)&1 == 1 }
}

func textbookTwoSeatTransfer(winner, loser, score float64) float64 {
	moved := kFactor * (score - 1/(1+math.Pow(10, (loser-winner)/400)))
	if moved < 0 {
		return -min(-moved, maxRating-loser, winner-MinRating)
	}
	return min(moved, maxRating-winner, loser-MinRating)
}

func TestCalculate_Properties(t *testing.T) {
	t.Parallel()

	t.Run("every result stays inside the ladder", func(t *testing.T) {
		t.Parallel()
		rapid.Check(t, func(t *rapid.T) {
			players := fieldWithTies(t)

			got := Calculate(players, drawnSettledPairs(t))

			require.Len(t, got, len(players), "every seat is rated exactly once")
			for _, p := range players {
				require.GreaterOrEqual(t, got[p.ID], MinRating, p.ID)
				require.LessOrEqual(t, got[p.ID], maxRating, p.ID)
			}
		})
	})

	t.Run("an established field that stayed only transfers rating", func(t *testing.T) {
		t.Parallel()
		rapid.Check(t, func(t *rapid.T) {
			players := establishedStayers(fieldWithTies(t))
			var net float64
			for _, p := range players {
				net -= p.Rating
			}

			for _, rating := range Calculate(players, nil) {
				net += rating
			}

			require.InDelta(t, 0.0, net, floatNoise)
		})
	})

	t.Run("a draw settles the same in any order", func(t *testing.T) {
		t.Parallel()
		rapid.Check(t, func(t *rapid.T) {
			players := strictField(t, MinRating, maxRating)
			for i := range players {
				players[i].Place = 1
			}
			shuffled := rapid.Permutation(players).Draw(t, "order")

			want := Calculate(players, nil)

			for id, rating := range Calculate(shuffled, nil) {
				require.InDelta(t, want[id], rating, floatNoise, id)
			}
		})
	})

	t.Run("two seats are textbook K=32 Elo", func(t *testing.T) {
		t.Parallel()
		rapid.Check(t, func(t *rapid.T) {
			winner := rapid.Float64Range(MinRating, maxRating).Draw(t, "winner")
			loser := rapid.Float64Range(MinRating, maxRating).Draw(t, "loser")
			loserPlace, score := 2, 1.0
			if rapid.Bool().Draw(t, "drawn") {
				loserPlace, score = 1, 0.5
			}

			got := Calculate([]Player{
				{ID: "winner", Rating: winner, Place: 1},
				{ID: "loser", Rating: loser, Place: loserPlace},
			}, nil)

			moved := textbookTwoSeatTransfer(winner, loser, score)
			require.InDelta(t, winner+moved, got["winner"], floatNoise)
			require.InDelta(t, loser-moved, got["loser"], floatNoise)
		})
	})

	t.Run("an established player never gains against a provisional one", func(t *testing.T) {
		t.Parallel()
		rapid.Check(t, func(t *rapid.T) {
			established := Player{ID: "established", Rating: rapid.Float64Range(MinRating, maxRating).Draw(t, "established")}
			fresh := Player{ID: "fresh", Rating: rapid.Float64Range(MinRating, maxRating).Draw(t, "fresh"), Provisional: true}
			order := []Player{established, fresh}
			if rapid.Bool().Draw(t, "freshWins") {
				order = []Player{fresh, established}
			}

			got := Calculate(order, nil)

			require.LessOrEqual(t, got["established"], established.Rating, "beaten by a fresh account, the established side pays")
			if order[0].ID == "established" {
				require.InDelta(t, established.Rating, got["established"], floatNoise, "beating a fresh account pays nothing")
				require.LessOrEqual(t, got["fresh"], fresh.Rating, "the fresh account still moves, so it converges")
			}
		})
	})

	t.Run("a leaver never ends above the rating they left with", func(t *testing.T) {
		t.Parallel()
		rapid.Check(t, func(t *rapid.T) {
			players := fieldWithTies(t)

			got := Calculate(players, drawnSettledPairs(t))

			for _, p := range players {
				if p.Left {
					require.LessOrEqual(t, got[p.ID], p.Rating, p.ID)
				}
			}
		})
	})

	t.Run("a table of leavers moves nobody", func(t *testing.T) {
		t.Parallel()
		rapid.Check(t, func(t *rapid.T) {
			players := fieldWithTies(t)
			for i := range players {
				players[i].Left = true
			}

			got := Calculate(players, nil)

			for _, p := range players {
				require.InDelta(t, p.Rating, got[p.ID], floatNoise, p.ID)
			}
		})
	})

	t.Run("a table whose every pair is settled moves nobody", func(t *testing.T) {
		t.Parallel()
		rapid.Check(t, func(t *rapid.T) {
			players := fieldWithTies(t)

			got := Calculate(players, func(int, int) bool { return true })

			for _, p := range players {
				require.InDelta(t, p.Rating, got[p.ID], floatNoise, p.ID)
			}
		})
	})
}

func TestCalculate_PlacementIsMonotonic(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		finish := strictField(t, MinRating+kFactor, maxRating-kFactor)
		upper := rapid.IntRange(0, len(finish)-2).Draw(t, "upper seat of the swapped neighbours")
		faller, climber := finish[upper].ID, finish[upper+1].ID
		swapped := slices.Clone(finish)
		swapped[upper], swapped[upper+1] = swapped[upper+1], swapped[upper]
		swapped[upper].Place, swapped[upper+1].Place = upper+1, upper+2

		before, after := Calculate(finish, nil), Calculate(swapped, nil)

		require.GreaterOrEqual(t, after[climber]+floatNoise, before[climber], "finishing higher paid less")
		require.LessOrEqual(t, after[faller]-floatNoise, before[faller], "finishing lower paid more")
		for _, p := range finish {
			if p.ID != climber && p.ID != faller {
				require.InDelta(t, before[p.ID], after[p.ID], floatNoise, "the swap moved a seat that was not part of it")
			}
		}
	})
}

func TestCalculate_FinishingHigherBetweenEstablishedStayersAlwaysPaysMore(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		finish := establishedStayers(strictField(t, MinRating+kFactor, maxRating-kFactor))
		upper := rapid.IntRange(0, len(finish)-2).Draw(t, "upper seat of the swapped neighbours")
		climber := finish[upper+1].ID
		swapped := slices.Clone(finish)
		swapped[upper], swapped[upper+1] = swapped[upper+1], swapped[upper]
		swapped[upper].Place, swapped[upper+1].Place = upper+1, upper+2

		before, after := Calculate(finish, nil), Calculate(swapped, nil)

		require.InDelta(t, stakePerPair(len(finish)), after[climber]-before[climber], floatNoise,
			"one place is worth exactly one pair's stake")
	})
}
