// Package poker is the Texas Hold'em table view.
package poker

import (
	"image/color"
	"math"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"

	tea "charm.land/bubbletea/v2"
)

type seat = logic.SeatView

type tableState struct {
	seats         []seat
	board         []deck.Card
	pot           uint
	pots          []uint
	street        string
	currentBet    uint
	toCall        uint
	handComplete  bool
	matchComplete bool
	handNumber    int
	handsTotal    int
	handWinners   []string
	winningHand   string
	coWinners     []string
	potResults    []logic.PotResult
	standings     []logic.Placing
	leftThisHand  []string

	raiseMin, raiseMax uint
	raiseOK            bool
	allInOK            bool
}

type model struct {
	gameview.Session
	tableState

	raising      bool
	raiseAmount  uint
	pendingAllIn game.Action
}

var flavour = finale.Flavour{
	Unit: finale.Chips, Glyphs: []string{"●"}, Inks: chipInks,
	Trophy: deck.Card{Rank: deck.Ace, Suit: deck.Spades},
}

func chipInks(t *styles.Theme) []color.Color {
	return []color.Color{t.Accent, t.Chips[1], t.Chips[2], t.Chips[3]}
}

func New(global router.GlobalContext, table *game.BoundEngine, slug string) tea.Model {
	session := gameview.NewSession(global, table, slug, flavour)
	m := &model{Session: session}
	m.OnMatchEnd(m.chipCounts)
	m.syncState()
	return m
}

func (m *model) chipCounts() map[string]int {
	chips := make(map[string]int, len(m.seats))
	for _, s := range m.seats {
		chips[s.PlayerID] = int(min(s.Chips, math.MaxInt32))
	}
	return chips
}

func (m *model) syncState() {
	heroID := m.HeroID()

	var t tableState
	m.Sync(func(state *game.State) { t = readTable(state, heroID) })
	sameDecision := m.Base.MyTurn && t.handNumber == m.handNumber && t.street == m.street && t.handComplete == m.handComplete
	m.tableState = t
	m.PlayedOut = m.heroPlayedOut()
	if m.handComplete {
		m.NoteResult(m.handNumber)
	}

	if !sameDecision {
		m.raising = false
		m.pendingAllIn = nil
	}
	if m.raising {
		m.raiseAmount = m.clampRaise(m.raiseAmount)
	}
}

func readTable(state *game.State, heroID string) tableState {
	finished := state.Phase == game.Finished
	e, isPoker := state.Extra.(*logic.State)
	if !isPoker {
		return tableState{matchComplete: finished, handComplete: finished}
	}
	t := tableState{
		seats:         logic.SeatsFor(state, heroID),
		board:         slices.Clone(e.Table),
		pot:           e.Pool,
		pots:          logic.CollectedPots(state),
		street:        e.Phase.String(),
		currentBet:    e.CurrentBet,
		toCall:        priceOfACall(e, heroID),
		handComplete:  e.HandComplete() || finished,
		matchComplete: e.MatchComplete || finished,
		handNumber:    e.HandNumber,
		handsTotal:    e.HandsTotal,
		handWinners:   e.WinnerNames(),
		winningHand:   e.WinningHand(),
		potResults:    logic.PotResults(state),
		leftThisHand:  logic.LeftThisHand(state),
		allInOK:       logic.AllInOK(state, heroID),
	}
	t.raiseMin, t.raiseMax, t.raiseOK = logic.RaiseBounds(state, heroID)
	if t.matchComplete {
		t.coWinners = logic.CoWinners(state)
		t.standings = logic.MatchStandings(state, heroID)
	}
	return t
}

func priceOfACall(e *logic.State, heroID string) uint {
	owed := e.ToCall(heroID)
	if hero := e.Seats[heroID]; hero != nil {
		return min(owed, hero.Chips)
	}
	return owed
}

func (m *model) clampRaise(amount uint) uint {
	return min(max(amount, m.raiseMin), m.raiseMax)
}

func (m *model) heroSeat() *seat {
	for i := range m.seats {
		if m.seats[i].IsHero {
			return &m.seats[i]
		}
	}
	return nil
}

func (m *model) canCheck() bool {
	return m.Base.MyTurn && m.toCall == 0 && !m.handComplete
}

func (m *model) canCall() bool {
	return m.Base.MyTurn && m.toCall > 0 && !m.handComplete
}

func (m *model) canRaise() bool {
	return m.Base.MyTurn && !m.handComplete && m.raiseOK
}

func (m *model) canAllIn() bool {
	return m.Base.MyTurn && !m.handComplete && m.allInOK
}

func (m *model) canFold() bool {
	return m.canCall()
}

func (m *model) canDeal() bool {
	return m.handComplete && !m.matchComplete && m.Base.MyTurn
}

func (m *model) heroBusted() bool {
	hero := m.heroSeat()
	return hero != nil && hero.Chips == 0
}

func (m *model) heroPlayedOut() bool {
	return m.heroBusted() && (m.handComplete || !m.heroSeat().AllIn)
}

func (m *model) wholeStack(streetTotal uint) bool {
	hero := m.heroSeat()
	return hero != nil && streetTotal >= hero.Bet+hero.Chips
}
