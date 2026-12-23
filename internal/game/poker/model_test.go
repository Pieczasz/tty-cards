package poker

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	modelMatches  = 300
	modelMaxSteps = 3000
)

// A second, simpler implementation of the betting rules. A leaver keeps their chair, so no index ever moves.
type modelTable struct {
	seats          []*modelSeat
	button, turn   int
	bet, minRaise  int
	street, hand   int
	handOver, done bool
}

type modelSeat struct {
	id                   string
	stack, bet, paid     int
	folded, allIn, acted bool
	betWhenActed         int
	left, forfeited      bool
	bustedAt             int
}

func (s *modelSeat) inTheGame() bool { return !s.left && s.stack > 0 }
func (s *modelSeat) canBet() bool    { return !s.left && !s.folded && !s.allIn }

func (s *modelSeat) payUpTo(bet int) {
	chips := min(bet-s.bet, s.stack)
	s.stack -= chips
	s.bet += chips
	s.paid += chips
	s.allIn = s.stack == 0
}

func (m *modelTable) nextSeat(from int, wanted func(*modelSeat) bool) (seat int, found bool) {
	for step := 1; step <= len(m.seats); step++ {
		if i := (from + step) % len(m.seats); wanted(m.seats[i]) {
			return i, true
		}
	}
	return from, false
}

func (m *modelTable) seatsWhere(wanted func(*modelSeat) bool) []*modelSeat {
	return slices.DeleteFunc(slices.Clone(m.seats), func(s *modelSeat) bool { return !wanted(s) })
}

func (m *modelTable) contenders() []*modelSeat {
	return m.seatsWhere(func(s *modelSeat) bool { return !s.folded })
}

func (m *modelTable) deal(button int) {
	m.hand++
	m.button, m.street, m.handOver = button, 0, false
	m.bet, m.minRaise = int(DefaultBigBlind), int(DefaultBigBlind)
	for _, s := range m.seats {
		s.bet, s.paid, s.allIn, s.acted, s.betWhenActed = 0, 0, false, false, 0
		s.folded = !s.inTheGame()
	}
	smallBlind, _ := m.nextSeat(button, (*modelSeat).inTheGame)
	if len(m.seatsWhere((*modelSeat).inTheGame)) == 2 {
		smallBlind = button
	}
	bigBlind, _ := m.nextSeat(smallBlind, (*modelSeat).inTheGame)
	m.seats[smallBlind].payUpTo(int(DefaultSmallBlind))
	m.seats[bigBlind].payUpTo(int(DefaultBigBlind))
	m.moveOn(bigBlind)
}

func (m *modelTable) moveOn(from int) {
	for ; len(m.contenders()) > 1 && m.street <= 3; m.street++ {
		if next, found := m.nextSeat(from, m.mustAct); found {
			m.turn = next
			return
		}
		m.bet, m.minRaise, from = 0, int(DefaultBigBlind), m.button
		for _, s := range m.seats {
			s.bet, s.acted, s.betWhenActed = 0, false, 0
		}
	}
	m.handOver = true
}

func (m *modelTable) mustAct(s *modelSeat) bool {
	nobodyToBetAgainst := len(m.seatsWhere((*modelSeat).canBet)) == 1 && m.mostAnOpponentCanPay(s) <= s.bet
	return s.canBet() && !nobodyToBetAgainst && (!s.acted || s.bet < m.bet)
}

func (m *modelTable) mostAnOpponentCanPay(bettor *modelSeat) int {
	most := 0
	for _, s := range m.contenders() {
		switch {
		case s == bettor:
		case s.left:
			most = max(most, s.bet)
		default:
			most = max(most, s.bet+s.stack)
		}
	}
	return most
}

func (m *modelTable) allows(action game.Action) bool {
	if _, next := action.(ActionNextHand); next || m.handOver {
		return next && m.handOver && !m.done
	}
	s := m.seats[m.turn]
	mayRaise := !s.acted || m.bet-s.betWhenActed >= m.minRaise
	switch a := action.(type) {
	case ActionFold, ActionCall:
		return m.bet > s.bet
	case ActionCheck:
		return m.bet == s.bet
	case ActionAllIn:
		return mayRaise || s.bet+s.stack <= m.bet
	case ActionRaiseTo:
		to, most := int(a.Amount), min(m.mostAnOpponentCanPay(s), s.bet+s.stack)
		return mayRaise && to > m.bet && to <= most && (to >= m.bet+m.minRaise || to == most)
	}
	return false
}

func (m *modelTable) play(action game.Action) {
	s := m.seats[m.turn]
	switch a := action.(type) {
	case ActionNextHand:
		button, _ := m.nextSeat(m.button, (*modelSeat).inTheGame)
		m.deal(button)
		return
	case ActionFold:
		s.folded = true
	case ActionCall:
		s.payUpTo(m.bet)
	case ActionRaiseTo:
		m.raise(s, int(a.Amount))
	case ActionAllIn:
		m.raise(s, s.bet+s.stack)
	}
	s.acted, s.betWhenActed = true, m.bet
	m.moveOn(m.turn)
}

func (m *modelTable) raise(s *modelSeat, to int) {
	s.payUpTo(to)
	if s.bet-m.bet >= m.minRaise {
		m.minRaise = s.bet - m.bet
		for _, other := range m.seats {
			other.acted = false
		}
	}
	m.bet = max(m.bet, s.bet)
}

func (m *modelTable) leave(i int) {
	s := m.seats[i]
	s.left, s.forfeited = true, s.bustedAt == 0
	if m.handOver {
		return
	}
	s.folded = s.folded || !s.allIn
	if i == m.turn {
		m.moveOn(i)
		return
	}
	m.moveOn(m.turn - 1 + len(m.seats))
}

// Pays every chip level on its own to whoever is best among those who paid that far.
func (m *modelTable) showdown(score func(id string) int) {
	contenders := m.contenders()
	if len(contenders) == 1 {
		for _, s := range m.seats {
			contenders[0].stack += s.paid
		}
		return
	}
	pot, players := 0, contenders
	for level := 1; ; level++ {
		paid := m.seatsWhere(func(s *modelSeat) bool { return s.paid >= level })
		eligible := slices.DeleteFunc(slices.Clone(paid), func(s *modelSeat) bool { return s.folded })
		if len(eligible) > 0 && !slices.Equal(eligible, players) {
			m.payOut(pot, players, score)
			pot, players = 0, eligible
		}
		if len(paid) == 0 {
			m.payOut(pot, players, score)
			return
		}
		pot += len(paid)
	}
}

func (m *modelTable) payOut(pot int, players []*modelSeat, score func(id string) int) {
	best := 0
	for _, s := range players {
		best = max(best, score(s.id))
	}
	winners := slices.DeleteFunc(slices.Clone(players), func(s *modelSeat) bool { return score(s.id) != best })
	slices.SortFunc(winners, m.oddChipsFirst)
	for i, s := range winners {
		s.stack += pot / len(winners)
		if i < pot%len(winners) {
			s.stack++
		}
	}
}

func (m *modelTable) oddChipsFirst(a, b *modelSeat) int {
	if a.left || b.left {
		return cmp.Or(compareBools(a.left, b.left), strings.Compare(a.id, b.id))
	}
	fromButton := func(s *modelSeat) int { return (slices.Index(m.seats, s) - m.button - 1 + len(m.seats)) % len(m.seats) }
	return cmp.Compare(fromButton(a), fromButton(b))
}

func compareBools(a, b bool) int {
	asInt := map[bool]int{true: 1}
	return cmp.Compare(asInt[a], asInt[b])
}

func (m *modelTable) closeHand() {
	for _, s := range m.seats {
		if s.stack == 0 && s.bustedAt == 0 {
			s.bustedAt = m.hand
		}
	}
}

func (m *modelTable) placeOf(s *modelSeat) int {
	place := 1
	for _, other := range m.seats {
		if cmp.Or(compareBools(other.forfeited, s.forfeited), cmp.Compare(s.stack, other.stack), cmp.Compare(s.bustedAt, other.bustedAt)) < 0 {
			place++
		}
	}
	return place
}

type modelMatch struct {
	*modelTable
	t       *testing.T
	luck    *rand.Rand
	engine  *game.Engine
	settled int
}

func TestMatch_AgreesWithASimplerModelOfTheRules(t *testing.T) {
	t.Parallel()
	for seed := range uint64(modelMatches) {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			t.Parallel()
			newModelMatch(t, rand.New(rand.NewPCG(seed, 0))).playOut()
		})
	}
}

func newModelMatch(t *testing.T, luck *rand.Rand) *modelMatch {
	t.Helper()
	players := make([]*game.Player, MinPlayers+luck.IntN(MaxPlayers-MinPlayers+1))
	for i := range players {
		players[i] = &game.Player{ID: fmt.Sprintf("p%d", i)}
	}
	engine := game.NewEngine(&Rules{}, players, game.WithTurnTimeout(0))
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)
	mm := &modelMatch{modelTable: &modelTable{}, t: t, luck: luck, engine: engine}
	engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](t, s)
		if luck.IntN(2) == 0 {
			mm.dealUnevenStacks(s, extra)
		}
		for _, p := range players {
			seat := extra.Seats[p.ID]
			mm.seats = append(mm.seats, &modelSeat{id: p.ID, stack: int(seat.Chips + seat.Bet)})
		}
		t.Logf("dealer p%d, chips before the blinds %v", extra.DealerIndex, mm.stacks())
		mm.deal(extra.DealerIndex)
	})
	return mm
}

func (mm *modelMatch) stacks() (all []int) {
	for _, seat := range mm.seats {
		all = append(all, seat.stack)
	}
	return all
}

func (mm *modelMatch) dealUnevenStacks(s *game.State, extra *State) {
	for _, p := range s.Players {
		extra.Seats[p.ID] = &Seat{Chips: DefaultBigBlind + 1 + uint(mm.luck.IntN(400))}
	}
	extra.HandNumber = 0
	require.NoError(mm.t, beginHandOrFinish(s, extra, extra.DealerIndex))
	s.CurrentTurn, s.OverrideNextTurn = *s.OverrideNextTurn, nil
}

func (mm *modelMatch) playOut() {
	leaveOdds := []int{modelMaxSteps * 100, 60, 12}[mm.luck.IntN(3)]
	for step := 0; ; step++ {
		require.Less(mm.t, step, modelMaxSteps, "the match does not end")
		mm.engine.WithState(func(s *game.State) { mm.compare(s, gametest.Extra[*State](mm.t, s)) })
		if mm.t.Failed() {
			mm.t.FailNow()
		}
		if mm.engine.IsFinished() {
			mm.compareStandings()
			return
		}
		if mm.luck.IntN(leaveOdds) == 0 {
			mm.removeSomebody()
			continue
		}
		mm.move()
	}
}

func (mm *modelMatch) compare(s *game.State, extra *State) {
	require.Equal(mm.t, mm.handOver, extra.HandComplete(), "hand %d is over", mm.hand)
	if mm.handOver && mm.settled < mm.hand {
		mm.settled = mm.hand
		mm.showdown(func(id string) int {
			mm.t.Logf("hand %d: %s shows %v on %v", mm.hand, id, cardsOf(s, id), extra.Table)
			return bestOfFive(slices.Concat(cardsOf(s, id), extra.Table))
		})
		mm.closeHand()
	}
	mm.done = mm.handOver && (mm.hand >= extra.HandsTotal || len(mm.seatsWhere((*modelSeat).inTheGame)) < MinPlayers)
	assert.Equal(mm.t, mm.done, extra.MatchComplete, "the match is over after hand %d", mm.hand)
	for _, seat := range mm.seats {
		assert.Equal(mm.t, seat.stack, int(extra.Seats[seat.id].Chips), "hand %d street %d: chips of %s", mm.hand, mm.street, seat.id)
	}
	if mm.handOver {
		return
	}
	assert.Equal(mm.t, mm.seats[mm.turn].id, s.Players[s.CurrentTurn].ID, "hand %d street %d: the seat on turn", mm.hand, mm.street)
	assert.Len(mm.t, extra.Table, []int{0, 3, 4, 5}[mm.street])
	for _, seat := range mm.seats {
		got := extra.Seats[seat.id]
		assert.Equal(mm.t, []any{seat.bet, seat.paid, seat.folded}, []any{int(got.Bet), int(got.Contributed), got.Folded},
			"hand %d street %d: bet, chips in the pot and fold of %s", mm.hand, mm.street, seat.id)
	}
}

func cardsOf(s *game.State, id string) []deck.Card {
	return playerByID(slices.Concat(s.Players, s.LeftPlayers), id).Cards
}

func (mm *modelMatch) removeSomebody() {
	here := mm.seatsWhere(func(s *modelSeat) bool { return !s.left })
	leaver := here[mm.luck.IntN(len(here))]
	mm.t.Logf("hand %d street %d: %s leaves", mm.hand, mm.street, leaver.id)
	mm.leave(slices.Index(mm.seats, leaver))
	mm.engine.RemovePlayer(leaver.id)
}

func (mm *modelMatch) move() {
	var moves []game.Action
	mm.engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](mm.t, s)
		id := s.Players[s.CurrentTurn].ID
		moves = mm.candidates(s, extra, id)
		for _, a := range moves {
			assert.Equal(mm.t, mm.allows(a), s.Rules.ValidateAction(s, a) == nil, "hand %d: %s may %#v", mm.hand, id, a)
		}
		assert.Equal(mm.t, mm.allows(ActionAllIn{}), AllInOK(s, id), "hand %d: the all-in the view offers %s", mm.hand, id)
	})
	legal := slices.DeleteFunc(moves, func(a game.Action) bool { return !mm.allows(a) })
	require.NotEmpty(mm.t, legal)
	chosen := legal[mm.luck.IntN(len(legal))]
	mm.t.Logf("hand %d street %d: %s plays %#v", mm.hand, mm.street, mm.engine.CurrentPlayerID(), chosen)
	require.NoError(mm.t, mm.engine.SubmitAction(mm.engine.CurrentPlayerID(), chosen))
	mm.play(chosen)
}

func (mm *modelMatch) candidates(s *game.State, extra *State, id string) []game.Action {
	lowest, highest, _ := RaiseBounds(s, id)
	moves := []game.Action{ActionFold{}, ActionCheck{}, ActionCheck{}, ActionCall{}, ActionCall{}, ActionAllIn{}, ActionNextHand{}}
	for _, amount := range []uint{
		0, lowest, lowest + 1, highest, highest + 1, extra.CurrentBet, extra.CurrentBet + 1,
		extra.CurrentBet + extra.MinRaise, uint(mm.luck.IntN(1200)),
	} {
		moves = append(moves, ActionRaiseTo{Amount: amount})
	}
	return moves
}

func (mm *modelMatch) compareStandings() {
	if mm.engine.EndReason() != game.EndReasonWin {
		return
	}
	want, got := map[string]int{}, map[string]int{}
	for _, seat := range mm.seats {
		want[seat.id] = mm.placeOf(seat)
	}
	for _, standing := range mm.engine.Standings() {
		got[standing.Player.ID] = standing.Place
	}
	assert.Equal(mm.t, want, got, "places")
}
