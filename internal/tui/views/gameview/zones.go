package gameview

import (
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
)

type TableZones[T any] struct {
	Left  []T
	Top   []T
	Right []T
}

const topCapacity = 4

func SplitZones[T any](opponents []T) TableZones[T] {
	n := len(opponents)
	if n == 0 {
		return TableZones[T]{}
	}

	side := max((n-topCapacity+1)/2, 0)
	if n > 1 && side == 0 {
		side = 1
	}

	return TableZones[T]{
		Left:  opponents[:side],
		Top:   opponents[side : n-side],
		Right: opponents[n-side:],
	}
}

const (
	artSeatLimit       = 3
	seatPaddingColumns = 2
	seatLabelRows      = 2
)

type opponentSeats struct {
	t       *styles.Theme
	base    BaseState
	zones   TableZones[game.PlayerSnapshot]
	minimal bool
}

func opponentSeatsOf(t *styles.Theme, base BaseState, compact bool) opponentSeats {
	return opponentSeats{
		t: t, base: base, zones: SplitZones(base.Opponents),
		minimal: !seatsShowTheClock(base, compact),
	}
}

func seatsShowTheClock(base BaseState, compact bool) bool {
	return !compact && len(base.Opponents) <= artSeatLimit
}

func RenderOpponentTop(t *styles.Theme, base BaseState, width int, compact bool) string {
	s := opponentSeatsOf(t, base, compact)
	share := seatBudget(width, len(s.zones.Top)) - seatPaddingColumns
	if row := s.topRow(func(o game.PlayerSnapshot) string { return s.seat(o, OrientationTop, share) }); styles.Width(row) <= width {
		return row
	}
	return s.topRow(func(o game.PlayerSnapshot) string { return s.label(o, share) })
}

func (s opponentSeats) topRow(draw func(game.PlayerSnapshot) string) string {
	parts := make([]string, len(s.zones.Top))
	for i, o := range s.zones.Top {
		parts[i] = styles.PadSides(seatPaddingColumns/2, draw(o))
	}
	return styles.JoinHorizontal(lg.Bottom, parts...)
}

func (s opponentSeats) sides(height int) (left, right string) {
	return s.stack(s.zones.Left, OrientationLeft, height), s.stack(s.zones.Right, OrientationRight, height)
}

func FitOpponentSides(t *styles.Theme, base BaseState, side, height int, compact bool) (left, right string) {
	s := opponentSeatsOf(t, base, compact)
	left, right = s.sides(height)
	if max(styles.Width(left), styles.Width(right)) <= side {
		return left, right
	}
	return s.labels(s.zones.Left, side), s.labels(s.zones.Right, side)
}

func (s opponentSeats) stack(seats []game.PlayerSnapshot, orientation Orientation, height int) string {
	budget := seatBudget(height, len(seats)) - seatLabelRows
	parts := make([]string, len(seats))
	for i, o := range seats {
		parts[i] = s.seat(o, orientation, budget)
	}
	return styles.JoinVertical(lg.Center, parts...)
}

func (s opponentSeats) labels(seats []game.PlayerSnapshot, width int) string {
	parts := make([]string, len(seats))
	for i, o := range seats {
		parts[i] = s.label(o, width)
	}
	return styles.JoinVertical(lg.Center, parts...)
}

func (s opponentSeats) label(o game.PlayerSnapshot, width int) string {
	name, count := seatLabel(s.t, o, s.onTurn(o), width)
	return styles.JoinVertical(lg.Center, name, s.withClock(count, o))
}

func (s opponentSeats) seat(o game.PlayerSnapshot, orientation Orientation, budget int) string {
	if s.minimal || budget < seatArtFloor(orientation) {
		return s.withClock(renderOpponentMinimal(s.t, o, s.onTurn(o)), o)
	}
	return renderOpponent(s.t, o, s.onTurn(o), orientation, s.base.TurnRemaining, budget)
}

func (s opponentSeats) withClock(line string, o game.PlayerSnapshot) string {
	if s.minimal || !s.onTurn(o) {
		return line
	}
	return AttachTurnClock(line, RenderTurnClock(s.t, s.base.TurnRemaining, false), OrientationLeft)
}

func (s opponentSeats) onTurn(o game.PlayerSnapshot) bool { return s.base.CurrentPlayerID == o.ID }

func seatBudget(total, seats int) int {
	if seats <= 0 {
		return 0
	}
	return max(total/seats, 0)
}

func seatArtFloor(orientation Orientation) int {
	if orientation == OrientationTop {
		return 1 + topCardsFrame
	}
	return 1 + sideCardsFrame
}
