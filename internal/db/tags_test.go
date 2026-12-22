package db

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/schema"
)

func TestModelsCarryNoDefaultTags(t *testing.T) {
	t.Parallel()
	for _, model := range []any{&User{}, &PublicSSHKey{}, &Game{}, &Ranking{}, &Match{}, &MatchParticipant{}} {
		s, err := schema.Parse(model, &sync.Map{}, schema.NamingStrategy{})
		require.NoError(t, err)
		for _, field := range s.Fields {
			_, tagged := field.TagSettings["DEFAULT"]
			assert.False(t, tagged, "%s.%s carries a default tag", s.Name, field.Name)
		}
	}
}
