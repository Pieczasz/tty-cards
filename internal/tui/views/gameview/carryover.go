package gameview

import (
	"math"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"
)

type carryOver struct {
	latestResult int
	heldSince    time.Time
}

const matchResult = math.MaxInt

func (s *Session) NoteResult(hand int) {
	if alreadySeen := hand <= s.carryOver.latestResult; alreadySeen {
		return
	}
	s.carryOver.latestResult = hand
	s.holdEnter()
}

func (s *Session) holdEnter() {
	s.carryOver.heldSince = time.Now()
}

func (s *Session) releaseEnter() {
	s.carryOver.heldSince = time.Time{}
}

func (s *Session) carriedOver(key string) bool {
	confirmsOrLeaves := key == components.KeyEnter || (key == components.KeyEsc && s.Base.Phase == game.Finished)
	return confirmsOrLeaves && time.Since(s.carryOver.heldSince) < finale.CarryOverGuard
}
