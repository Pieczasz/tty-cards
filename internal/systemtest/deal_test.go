package systemtest

import (
	"slices"
	"testing"
	"testing/cryptotest"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"

	"github.com/stretchr/testify/assert"
)

type opening struct {
	first string
	piles [][]deck.Card
}

func openingFrom(t *testing.T, cryptoSeed uint64, entry catalog.Entry) opening {
	t.Helper()
	cryptotest.SetGlobalRandom(t, cryptoSeed)
	manager, _ := newManager(t)
	_, engine, _ := startFilledLobby(t, manager, entry.Slug, entry.MinPlayers, false)

	dealt := opening{first: engine.CurrentPlayerID()}
	engine.WithState(func(s *game.State) {
		dealt.piles = append(dealt.piles, s.Deck.Cards())
		for _, p := range s.Players {
			dealt.piles = append(dealt.piles, slices.Clone(p.Cards))
		}
	})
	return dealt
}

//nolint:paralleltest // seeds the process-wide crypto/rand
func TestDeal_AtALobbysTableIsDecidedByCryptoRandAlone(t *testing.T) {
	for _, entry := range catalog.Games {
		t.Run(entry.Slug, func(t *testing.T) {
			first := openingFrom(t, 1, entry)
			assert.Equal(t, first, openingFrom(t, 1, entry), "something other than crypto/rand decided the deal")
			assert.NotEqual(t, first.piles, openingFrom(t, 2, entry).piles, "the deal does not depend on crypto/rand")
		})
	}
}
