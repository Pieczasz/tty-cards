// Package rating decides what a finished match pays each seat: who is written, who is
// provisional, and which pairs have spent their daily budget. It reads and writes nothing.
package rating

import (
	"fmt"
	"slices"
	"time"

	"uuid"

	"github.com/Pieczasz/tty-cards/internal/elo"
)

const (
	provisionalMatches   = 5
	ProvisionalAge       = 72 * time.Hour
	MaxSamePairingPerDay = 3
)

type Scope int

const (
	EverySeat Scope = iota
	LeaversOnly
)

func (s Scope) Written(seats []Seat) []Seat {
	if s == EverySeat {
		return seats
	}
	return slices.DeleteFunc(slices.Clone(seats), func(seat Seat) bool { return !seat.Left })
}

type Seat struct {
	UserID         uuid.UUID
	Place          int
	Left           bool
	AccountCreated time.Time
}

type Account struct {
	Created time.Time
	Erased  bool
}

type Finish struct {
	UserIDs []uuid.UUID
	Places  []int
	Leavers []uuid.UUID
}

func (f Finish) UnerasedSeats(accounts map[uuid.UUID]Account) []Seat {
	seats := make([]Seat, 0, len(f.UserIDs))
	for i, id := range f.UserIDs {
		if account := accounts[id]; !account.Erased {
			seats = append(seats, Seat{
				UserID: id, Place: PlaceAt(f.Places, i), Left: slices.Contains(f.Leavers, id), AccountCreated: account.Created,
			})
		}
	}
	return seats
}

func IDs(seats []Seat) []uuid.UUID {
	ids := make([]uuid.UUID, len(seats))
	for i, s := range seats {
		ids[i] = s.UserID
	}
	return ids
}

func PlaceAt(places []int, i int) int {
	if i < len(places) && places[i] > 0 {
		return places[i]
	}
	return i + 1
}

type Standing struct {
	Elo           uint32
	MatchesPlayed uint64
}

type Pair [2]uuid.UUID

func pairOf(a, b uuid.UUID) Pair {
	if a.Compare(b) > 0 {
		return Pair{b, a}
	}
	return Pair{a, b}
}

type PastSeat struct {
	UserID uuid.UUID
	Moved  bool
}

func PairCounts(pastTables [][]PastSeat) map[Pair]int {
	counts := make(map[Pair]int)
	for _, table := range pastTables {
		for i, a := range table {
			for _, b := range table[i+1:] {
				if a.Moved || b.Moved {
					counts[pairOf(a.UserID, b.UserID)]++
				}
			}
		}
	}
	return counts
}

type Table struct {
	Seats         []Seat
	Current       map[uuid.UUID]Standing
	RatedPairings map[Pair]int
	Scope         Scope
	Now           time.Time
}

type Write struct {
	UserID uuid.UUID
	Elo    uint32
	Delta  int
}

type Result struct {
	Writes      []Write
	CappedPairs int
}

func (r Result) Rated() bool  { return len(r.Writes) > 0 }
func (r Result) Damped() bool { return r.CappedPairs > 0 }

func Rate(t Table) (Result, error) {
	written := t.Scope.Written(t.Seats)
	if len(written) == 0 {
		return Result{}, nil
	}
	newRatings := elo.Calculate(t.players(), t.capped)
	writes := make([]Write, 0, len(written))
	for _, seat := range written {
		current, seeded := t.Current[seat.UserID]
		if !seeded {
			return Result{}, fmt.Errorf("no ranking row for user %s", seat.UserID)
		}
		stored := elo.ToUint32(newRatings[seat.UserID.String()])
		writes = append(writes, Write{UserID: seat.UserID, Elo: stored, Delta: int(stored) - int(current.Elo)})
	}
	return Result{Writes: writes, CappedPairs: t.cappedPairs()}, nil
}

func (t Table) players() []elo.Player {
	players := make([]elo.Player, len(t.Seats))
	for i, seat := range t.Seats {
		players[i] = elo.Player{
			ID:          seat.UserID.String(),
			Rating:      t.ratingOf(seat),
			Place:       seat.Place,
			Provisional: t.provisional(seat),
			Left:        seat.Left,
		}
	}
	return players
}

func (t Table) ratingOf(seat Seat) float64 {
	if standing, ranked := t.Current[seat.UserID]; ranked {
		return float64(standing.Elo)
	}
	return elo.DefaultRating
}

func (t Table) provisional(seat Seat) bool {
	standing, ranked := t.Current[seat.UserID]
	fewResults := !ranked || standing.MatchesPlayed < provisionalMatches
	youngAccount := t.Now.Sub(seat.AccountCreated) < ProvisionalAge
	return fewResults || youngAccount
}

func (t Table) capped(i, j int) bool {
	return t.RatedPairings[pairOf(t.Seats[i].UserID, t.Seats[j].UserID)] >= MaxSamePairingPerDay
}

func (t Table) cappedPairs() int {
	capped := 0
	for i := range t.Seats {
		for j := i + 1; j < len(t.Seats); j++ {
			if t.capped(i, j) {
				capped++
			}
		}
	}
	return capped
}
