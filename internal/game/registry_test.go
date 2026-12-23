package game

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fakeModule(name, slug string) Module {
	return Module{Name: name, Slug: slug, MinPlayers: 2, MaxPlayers: 4, Factory: func() Rules { return &MockRules{} }}
}

func TestRegistry_ModuleLooksUpBySlug(t *testing.T) {
	t.Parallel()
	r := NewRegistry(fakeModule("Crazy Eights", "crazy_eights"))

	mod, ok := r.Module("crazy_eights")
	require.True(t, ok)
	assert.Equal(t, "Crazy Eights", mod.Name)

	_, ok = r.Module("Crazy Eights")
	assert.False(t, ok, "the display name is not the registry key")
}

func TestNewRegistry_RejectsAMisdeclaredGame(t *testing.T) {
	t.Parallel()

	factory := func() Rules { return &MockRules{} }
	tests := []struct {
		name string
		mods []Module
	}{
		{name: "no display name", mods: []Module{{Slug: "s", MinPlayers: 2, MaxPlayers: 2, Factory: factory}}},
		{name: "no slug", mods: []Module{{Name: "N", MinPlayers: 2, MaxPlayers: 2, Factory: factory}}},
		{name: "no factory", mods: []Module{{Name: "N", Slug: "s", MinPlayers: 2, MaxPlayers: 2}}},
		{name: "no seat bounds", mods: []Module{{Name: "N", Slug: "s", Factory: factory}}},
		{name: "a max below the min", mods: []Module{{Name: "N", Slug: "s", MinPlayers: 4, MaxPlayers: 2, Factory: factory}}},
		{name: "a name declared twice", mods: []Module{fakeModule("Poker", "old"), fakeModule("Poker", "new")}},
		{name: "a slug declared twice", mods: []Module{fakeModule("Poker", "poker"), fakeModule("Texas", "poker")}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Panics(t, func() { NewRegistry(tt.mods...) })
		})
	}
}
