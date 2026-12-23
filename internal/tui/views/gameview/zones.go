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

func RenderOpponentTop(t *styles.Theme, base BaseState, width int, compact bool) string {
	zones := SplitZones(base.Opponents)
	if len(zones.Top) == 0 {
		return ""
	}
	share := seatBudget(width, len(zones.Top)) - seatPaddingColumns

	parts := make([]string, 0, len(zones.Top))
	minimal := minimalSeats(base, compact)
	for _, o := range zones.Top {
		parts = append(parts, styles.PadSides(seatPaddingColumns/2, renderOpponentSeat(t, base, o, OrientationTop, share, minimal)))
	}
	if row := styles.JoinHorizontal(lg.Bottom, parts...); styles.Width(row) <= width {
		return row
	}
	return renderTopLabels(t, base, zones.Top, share)
}

func renderTopLabels(t *styles.Theme, base BaseState, seats []game.PlayerSnapshot, share int) string {
	parts := make([]string, 0, len(seats))
	for _, o := range seats {
		parts = append(parts, styles.PadSides(seatPaddingColumns/2, renderStackedLabel(t, base, o, share)))
	}
	return styles.JoinHorizontal(lg.Bottom, parts...)
}

func RenderOpponentSides(t *styles.Theme, base BaseState, height int, compact bool) (left, right string) {
	zones := SplitZones(base.Opponents)
	minimal := minimalSeats(base, compact)
	return renderOpponentStack(t, base, zones.Left, OrientationLeft, seatBudget(height, len(zones.Left)), minimal),
		renderOpponentStack(t, base, zones.Right, OrientationRight, seatBudget(height, len(zones.Right)), minimal)
}

func FitOpponentSides(t *styles.Theme, base BaseState, width, height int, compact bool) (left, right string) {
	left, right = RenderOpponentSides(t, base, height, compact)
	side := maxSideWidth(width)
	if max(styles.Width(left), styles.Width(right)) <= side {
		return left, right
	}
	zones := SplitZones(base.Opponents)
	return renderStackedLabels(t, base, zones.Left, side), renderStackedLabels(t, base, zones.Right, side)
}

func renderStackedLabels(t *styles.Theme, base BaseState, seats []game.PlayerSnapshot, width int) string {
	parts := make([]string, 0, len(seats))
	for _, o := range seats {
		parts = append(parts, renderStackedLabel(t, base, o, width))
	}
	return styles.JoinVertical(lg.Center, parts...)
}

func renderStackedLabel(t *styles.Theme, base BaseState, o game.PlayerSnapshot, width int) string {
	name, count := seatLabel(t, o, base.CurrentPlayerID == o.ID, width)
	return styles.JoinVertical(lg.Center, name, count)
}

func minimalSeats(base BaseState, compact bool) bool {
	return compact || len(base.Opponents) > artSeatLimit
}

func seatBudget(total, seats int) int {
	if seats <= 0 {
		return 0
	}
	return max(total/seats, 0)
}

func renderOpponentStack(
	t *styles.Theme,
	base BaseState,
	seats []game.PlayerSnapshot,
	orientation Orientation,
	budget int,
	minimal bool,
) string {
	if len(seats) == 0 {
		return ""
	}
	parts := make([]string, 0, len(seats))
	for _, o := range seats {
		parts = append(parts, renderOpponentSeat(t, base, o, orientation, budget-seatLabelRows, minimal))
	}
	return styles.JoinVertical(lg.Center, parts...)
}

func seatArtFloor(orientation Orientation) int {
	if orientation == OrientationTop {
		return 1 + topCardsFrame
	}
	return 1 + sideCardsFrame
}

func renderOpponentSeat(
	t *styles.Theme,
	base BaseState,
	o game.PlayerSnapshot,
	orientation Orientation,
	budget int,
	minimal bool,
) string {
	isTurn := base.CurrentPlayerID == o.ID
	if minimal || budget < seatArtFloor(orientation) {
		return renderOpponentMinimal(t, o, isTurn)
	}
	return renderOpponent(t, o, isTurn, orientation, base.TurnRemaining, budget)
}
