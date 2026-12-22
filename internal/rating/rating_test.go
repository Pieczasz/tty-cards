package rating

import (
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

var (
	now          = time.Date(2026, time.December, 20, 12, 0, 0, 0, time.UTC)
	oldAccount   = now.Add(-ProvisionalAge)
	youngAccount = oldAccount.Add(time.Second)
)

func uid(n byte) uuid.UUID {
	var id uuid.UUID
	id[15] = n
	return id
}

func stayed(id uuid.UUID, place int) Seat {
	return Seat{UserID: id, Place: place, AccountCreated: oldAccount}
}

func left(id uuid.UUID, place int) Seat {
	return Seat{UserID: id, Place: place, Left: true, AccountCreated: oldAccount}
}

func young(seat Seat) Seat {
	seat.AccountCreated = youngAccount
	return seat
}

func established(elo uint32) Standing { return Standing{Elo: elo, MatchesPlayed: provisionalMatches} }

func TestRate(t *testing.T) {
	t.Parallel()
	a, b, c, d := uid(1), uid(2), uid(3), uid(4)

	tests := []struct {
		name       string
		table      Table
		want       []Write
		wantCapped int
	}{
		{
			name: "an even pair moves sixteen each way",
			table: Table{
				Seats:   []Seat{stayed(a, 1), stayed(b, 2)},
				Current: map[uuid.UUID]Standing{a: established(1500), b: established(1500)},
			},
			want: []Write{{a, 1516, 16}, {b, 1484, -16}},
		},
		{
			name: "beating a seat with too few results pays the established one nothing",
			table: Table{
				Seats: []Seat{stayed(a, 1), stayed(b, 2)},
				Current: map[uuid.UUID]Standing{
					a: established(1500), b: {Elo: 1500, MatchesPlayed: provisionalMatches - 1},
				},
			},
			want: []Write{{a, 1500, 0}, {b, 1484, -16}},
		},
		{
			name: "beating a young account pays the established one nothing, however many results it has",
			table: Table{
				Seats:   []Seat{stayed(a, 1), young(stayed(b, 2))},
				Current: map[uuid.UUID]Standing{a: established(1500), b: {Elo: 1500, MatchesPlayed: 100}},
			},
			want: []Write{{a, 1500, 0}, {b, 1484, -16}},
		},
		{
			name: "losing to a provisional seat still costs the established one",
			table: Table{
				Seats:   []Seat{stayed(a, 1), stayed(b, 2)},
				Current: map[uuid.UUID]Standing{a: {Elo: 1500, MatchesPlayed: 0}, b: established(1500)},
			},
			want: []Write{{a, 1516, 16}, {b, 1484, -16}},
		},
		{
			name: "two provisional seats rate like any pair",
			table: Table{
				Seats:   []Seat{young(stayed(a, 1)), stayed(b, 2)},
				Current: map[uuid.UUID]Standing{a: established(1500), b: {Elo: 1500}},
			},
			want: []Write{{a, 1516, 16}, {b, 1484, -16}},
		},
		{
			name: "an even draw moves nobody",
			table: Table{
				Seats:   []Seat{stayed(a, 1), stayed(b, 1)},
				Current: map[uuid.UUID]Standing{a: established(1500), b: established(1500)},
			},
			want: []Write{{a, 1500, 0}, {b, 1500, 0}},
		},
		{
			name: "a pair one short of its daily budget still pays",
			table: Table{
				Seats:         []Seat{stayed(a, 1), stayed(b, 2)},
				Current:       map[uuid.UUID]Standing{a: established(1500), b: established(1500)},
				RatedPairings: map[Pair]int{pairOf(a, b): MaxSamePairingPerDay - 1},
			},
			want: []Write{{a, 1516, 16}, {b, 1484, -16}},
		},
		{
			name: "a pair that spent its daily budget is written and not moved",
			table: Table{
				Seats:         []Seat{stayed(a, 1), stayed(b, 2)},
				Current:       map[uuid.UUID]Standing{a: established(1500), b: established(1500)},
				RatedPairings: map[Pair]int{pairOf(b, a): MaxSamePairingPerDay},
			},
			want:       []Write{{a, 1500, 0}, {b, 1500, 0}},
			wantCapped: 1,
		},
		{
			name: "a capped pair leaves the stranger who beat them both paid in full",
			table: Table{
				Seats:         []Seat{stayed(a, 1), stayed(b, 2), stayed(c, 3)},
				Current:       map[uuid.UUID]Standing{a: established(1500), b: established(1800), c: established(1400)},
				RatedPairings: map[Pair]int{pairOf(b, c): MaxSamePairingPerDay},
			},
			want:       []Write{{a, 1519, 19}, {b, 1786, -14}, {c, 1394, -6}},
			wantCapped: 1,
		},
		{
			name: "two leavers of an ordinary result both pay the seat that stayed and exchange nothing",
			table: Table{
				Seats:   []Seat{stayed(a, 1), left(b, 2), left(c, 2)},
				Current: map[uuid.UUID]Standing{a: established(1500), b: established(1800), c: established(1500)},
			},
			want: []Write{{a, 1522, 22}, {b, 1786, -14}, {c, 1492, -8}},
		},
		{
			name: "an interrupted match writes only its leaver, and a seat with no row plays at the default",
			table: Table{
				Seats:   []Seat{stayed(a, 1), stayed(b, 2), left(c, 3)},
				Current: map[uuid.UUID]Standing{b: established(1500), c: established(1500)},
				Scope:   LeaversOnly,
			},
			want: []Write{{c, 1484, -16}},
		},
		{
			name: "two tied leavers of an interrupted match are each charged",
			table: Table{
				Seats:   []Seat{stayed(a, 1), left(b, 2), left(d, 2)},
				Current: map[uuid.UUID]Standing{a: established(1500), b: established(1600), d: established(1400)},
				Scope:   LeaversOnly,
			},
			want: []Write{{b, 1590, -10}, {d, 1394, -6}},
		},
		{
			name: "an interrupted match with nobody left to charge is not rated",
			table: Table{
				Seats:         []Seat{stayed(a, 1), stayed(b, 2)},
				Current:       map[uuid.UUID]Standing{a: established(1500), b: established(1500)},
				RatedPairings: map[Pair]int{pairOf(a, b): MaxSamePairingPerDay},
				Scope:         LeaversOnly,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.table.Now = now

			got, err := Rate(tt.table)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got.Writes)
			assert.Equal(t, tt.wantCapped, got.CappedPairs)
			assert.Equal(t, tt.wantCapped > 0, got.Damped())
			assert.Equal(t, len(tt.want) > 0, got.Rated())
		})
	}
}

func TestRate_AnAccountStopsBeingProvisionalAtExactlyProvisionalAge(t *testing.T) {
	t.Parallel()
	a, b := uid(1), uid(2)
	winnerGain := func(loserCreated time.Time) int {
		got, err := Rate(Table{
			Seats:   []Seat{stayed(a, 1), {UserID: b, Place: 2, AccountCreated: loserCreated}},
			Current: map[uuid.UUID]Standing{a: established(1500), b: established(1500)},
			Now:     now,
		})
		require.NoError(t, err)
		return got.Writes[0].Delta
	}

	assert.Zero(t, winnerGain(now), "an account created this instant")
	assert.Zero(t, winnerGain(now.Add(-ProvisionalAge+time.Nanosecond)))
	assert.Equal(t, 16, winnerGain(now.Add(-ProvisionalAge)))
	assert.Equal(t, 16, winnerGain(time.Time{}), "an account with no recorded creation is not young")
}

func TestRate_AnAccountStopsBeingProvisionalAtItsFifthResult(t *testing.T) {
	t.Parallel()
	a, b := uid(1), uid(2)
	winnerGain := func(loserResults uint64) int {
		got, err := Rate(Table{
			Seats:   []Seat{stayed(a, 1), stayed(b, 2)},
			Current: map[uuid.UUID]Standing{a: established(1500), b: {Elo: 1500, MatchesPlayed: loserResults}},
			Now:     now,
		})
		require.NoError(t, err)
		return got.Writes[0].Delta
	}

	assert.Zero(t, winnerGain(4))
	assert.Equal(t, 16, winnerGain(5))
}

func TestRate_AWrittenSeatWithoutARowIsAnError(t *testing.T) {
	t.Parallel()
	_, err := Rate(Table{
		Seats:   []Seat{stayed(uid(1), 1), stayed(uid(2), 2)},
		Current: map[uuid.UUID]Standing{uid(1): established(1500)},
		Now:     now,
	})
	assert.ErrorContains(t, err, "no ranking row for user "+uid(2).String())
}

func TestScopeWritten(t *testing.T) {
	t.Parallel()
	seats := []Seat{left(uid(1), 3), stayed(uid(2), 1), left(uid(3), 3)}
	untouched := []Seat{left(uid(1), 3), stayed(uid(2), 1), left(uid(3), 3)}

	assert.Equal(t, seats, EverySeat.Written(seats))
	assert.Equal(t, []Seat{left(uid(1), 3), left(uid(3), 3)}, LeaversOnly.Written(seats), "seat order, stayers dropped")
	assert.Equal(t, untouched, seats, "Written must not edit the caller's slice")
	assert.Empty(t, LeaversOnly.Written([]Seat{stayed(uid(1), 1)}))
}

func TestFinishUnerasedSeats(t *testing.T) {
	t.Parallel()
	finish := Finish{
		UserIDs: []uuid.UUID{uid(1), uid(2), uid(3), uid(4)},
		Places:  []int{1, 2, 2, 4},
		Leavers: []uuid.UUID{uid(4), uid(2), uid(9)},
	}
	accounts := map[uuid.UUID]Account{
		uid(1): {Created: oldAccount},
		uid(2): {Created: oldAccount, Erased: true},
		uid(3): {Created: youngAccount},
	}

	got := finish.UnerasedSeats(accounts)

	assert.Equal(t, []Seat{
		{UserID: uid(1), Place: 1, AccountCreated: oldAccount},
		{UserID: uid(3), Place: 2, AccountCreated: youngAccount},
		{UserID: uid(4), Place: 4, Left: true},
	}, got, "an erased seat must not shift the others' places, and a leaver not seated is ignored")
	assert.Equal(t, []uuid.UUID{uid(1), uid(3), uid(4)}, IDs(got))
	assert.Equal(t, []Seat{{UserID: uid(1), Place: 1}, {UserID: uid(2), Place: 2}},
		Finish{UserIDs: []uuid.UUID{uid(1), uid(2)}}.UnerasedSeats(nil))
}

func TestPlaceAt(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		places []int
		index  int
		want   int
	}{
		{name: "no tie information", places: nil, index: 2, want: 3},
		{name: "explicit places", places: []int{1, 1, 3}, index: 1, want: 1},
		{name: "index past the slice", places: []int{1}, index: 4, want: 5},
		{name: "a zero place is no place", places: []int{0, 2}, index: 0, want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, PlaceAt(tt.places, tt.index))
		})
	}
}

func TestPairOfIgnoresOrder(t *testing.T) {
	t.Parallel()
	assert.Equal(t, pairOf(uid(7), uid(8)), pairOf(uid(8), uid(7)))
	assert.NotEqual(t, pairOf(uid(7), uid(8)), pairOf(uid(7), uid(9)))
}

func TestPairCounts(t *testing.T) {
	t.Parallel()
	moved := func(n byte) PastSeat { return PastSeat{UserID: uid(n), Moved: true} }
	unmoved := func(n byte) PastSeat { return PastSeat{UserID: uid(n)} }

	tests := []struct {
		name   string
		tables [][]PastSeat
		want   map[Pair]int
	}{
		{name: "nothing recent", tables: nil, want: map[Pair]int{}},
		{name: "a lone seat forms no pair", tables: [][]PastSeat{{moved(7)}}, want: map[Pair]int{}},
		{
			name:   "one meeting",
			tables: [][]PastSeat{{moved(7), moved(8)}},
			want:   map[Pair]int{pairOf(uid(7), uid(8)): 1},
		},
		{
			name: "the same pair padded with a different third each time",
			tables: [][]PastSeat{
				{moved(7), moved(8), moved(9)},
				{moved(8), moved(10), moved(7)},
				{moved(11), moved(7), moved(8)},
			},
			want: map[Pair]int{
				pairOf(uid(7), uid(8)): 3,
				pairOf(uid(7), uid(9)): 1, pairOf(uid(8), uid(9)): 1,
				pairOf(uid(7), uid(10)): 1, pairOf(uid(8), uid(10)): 1,
				pairOf(uid(7), uid(11)): 1, pairOf(uid(8), uid(11)): 1,
			},
		},
		{
			name:   "a busy seat with different partners is not a busy pair",
			tables: [][]PastSeat{{moved(7), moved(8)}, {moved(7), moved(9)}, {moved(7), moved(10)}},
			want: map[Pair]int{
				pairOf(uid(7), uid(8)): 1, pairOf(uid(7), uid(9)): 1, pairOf(uid(7), uid(10)): 1,
			},
		},
		{
			name:   "a meeting that moved neither of the two spends none of their budget",
			tables: [][]PastSeat{{unmoved(7), unmoved(8)}, {unmoved(8), unmoved(7)}},
			want:   map[Pair]int{},
		},
		{
			name:   "one of the two moving is enough",
			tables: [][]PastSeat{{unmoved(7), moved(8)}, {moved(7), unmoved(8)}},
			want:   map[Pair]int{pairOf(uid(7), uid(8)): 2},
		},
		{
			name:   "a third seat moving does not spend the budget of the two who did not",
			tables: [][]PastSeat{{unmoved(7), unmoved(8), moved(9)}},
			want:   map[Pair]int{pairOf(uid(7), uid(9)): 1, pairOf(uid(8), uid(9)): 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, PairCounts(tt.tables))
		})
	}
}

func TestThresholdsArePositive(t *testing.T) {
	t.Parallel()
	require.Positive(t, provisionalMatches)
	require.Positive(t, ProvisionalAge)
	require.Positive(t, MaxSamePairingPerDay)
}

func genTable(t *rapid.T) Table {
	n := rapid.IntRange(2, 6).Draw(t, "seats")
	place := 1
	table := Table{Current: make(map[uuid.UUID]Standing, n), RatedPairings: map[Pair]int{}, Now: now}
	for i := range n {
		if i > 0 && !rapid.Bool().Draw(t, "tied") {
			place = i + 1
		}
		table.Seats = append(table.Seats, Seat{
			UserID:         uid(byte(i + 1)),
			Place:          place,
			Left:           rapid.Bool().Draw(t, "left"),
			AccountCreated: now.Add(-time.Duration(rapid.Int64Range(0, int64(2*ProvisionalAge)).Draw(t, "account age"))),
		})
	}
	if rapid.Bool().Draw(t, "interrupted") {
		table.Scope = LeaversOnly
	}
	for i, seat := range table.Seats {
		unwritten := table.Scope == LeaversOnly && !seat.Left
		if !unwritten || !rapid.Bool().Draw(t, "no row") {
			table.Current[seat.UserID] = Standing{
				Elo:           rapid.Uint32Range(100, 4000).Draw(t, "elo"),
				MatchesPlayed: rapid.Uint64Range(0, 2*provisionalMatches).Draw(t, "played"),
			}
		}
		for _, other := range table.Seats[i+1:] {
			table.RatedPairings[pairOf(seat.UserID, other.UserID)] = rapid.IntRange(0, MaxSamePairingPerDay+2).Draw(t, "pairings")
		}
	}
	return table
}

func pairsAtOrOverBudget(table Table) int {
	capped := 0
	for _, count := range table.RatedPairings {
		if count >= MaxSamePairingPerDay {
			capped++
		}
	}
	return capped
}

func TestRate_Properties(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		table := genTable(t)

		got, err := Rate(table)
		require.NoError(t, err)

		written := table.Scope.Written(table.Seats)
		require.Len(t, got.Writes, len(written), "the writes are not the scope's seats")
		assert.Equal(t, len(written) > 0, got.Rated())
		for i, w := range got.Writes {
			old := table.Current[w.UserID].Elo
			assert.Equal(t, written[i].UserID, w.UserID, "the writes are not in seat order")
			assert.Equal(t, int(w.Elo)-int(old), w.Delta, "the delta is not what was stored")
			assert.GreaterOrEqual(t, w.Elo, uint32(100))
			assert.LessOrEqual(t, w.Elo, uint32(4000))
			if written[i].Left {
				assert.LessOrEqual(t, w.Delta, 0, "quitting paid")
			}
		}
		if got.Rated() {
			assert.Equal(t, pairsAtOrOverBudget(table), got.CappedPairs)
		}
		assert.Equal(t, got.CappedPairs > 0, got.Damped())
	})
}

func TestRate_ATableWhoseEveryPairIsSettledMovesNobody(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		table := genTable(t)
		for pair := range table.RatedPairings {
			table.RatedPairings[pair] = MaxSamePairingPerDay
		}

		got, err := Rate(table)
		require.NoError(t, err)

		for _, w := range got.Writes {
			assert.Zero(t, w.Delta)
		}
	})
}

func TestRate_ASettledPairDoesNotChangeWhatAStrangerIsPaid(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		stranger, p, q := uid(1), uid(2), uid(3)
		order := rapid.Permutation([]uuid.UUID{stranger, p, q}).Draw(t, "finish order")
		table := Table{Current: map[uuid.UUID]Standing{}, Now: now}
		for i, id := range order {
			table.Seats = append(table.Seats, stayed(id, i+1))
			table.Current[id] = established(rapid.Uint32Range(200, 3900).Draw(t, "elo"))
		}
		deltaOfStranger := func(result Result) int {
			for _, w := range result.Writes {
				if w.UserID == stranger {
					return w.Delta
				}
			}
			return 0
		}

		uncapped, err := Rate(table)
		require.NoError(t, err)
		table.RatedPairings = map[Pair]int{pairOf(p, q): MaxSamePairingPerDay}
		capped, err := Rate(table)
		require.NoError(t, err)

		assert.Equal(t, deltaOfStranger(uncapped), deltaOfStranger(capped))
		assert.Equal(t, 1, capped.CappedPairs)
	})
}

func TestRate_EstablishedTableIsConservedUpToRounding(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		table := genTable(t)
		table.Scope, table.RatedPairings = EverySeat, nil
		for i, seat := range table.Seats {
			table.Seats[i] = stayed(seat.UserID, seat.Place)
			table.Current[seat.UserID] = established(rapid.Uint32Range(100, 4000).Draw(t, "elo"))
		}

		got, err := Rate(table)
		require.NoError(t, err)

		sum := 0
		for _, w := range got.Writes {
			sum += w.Delta
		}
		assert.LessOrEqual(t, 2*max(sum, -sum), len(got.Writes), "ratings minted or burned: %+v", got.Writes)
	})
}

func TestRate_ADrawIsSymmetric(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		a, b := uid(1), uid(2)
		ra := rapid.Uint32Range(100, 4000).Draw(t, "a")
		rb := rapid.Uint32Range(100, 4000).Draw(t, "b")

		got, err := Rate(Table{
			Seats:   []Seat{stayed(a, 1), stayed(b, 1)},
			Current: map[uuid.UUID]Standing{a: established(ra), b: established(rb)},
			Now:     now,
		})
		require.NoError(t, err)

		da, db := got.Writes[0].Delta, got.Writes[1].Delta
		assert.Equal(t, -da, db)
		if ra < rb {
			assert.GreaterOrEqual(t, da, 0, "the lower-rated side lost a draw")
		}
	})
}
