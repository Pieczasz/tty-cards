package repository_test

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/repository"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConnect_Failure(t *testing.T) {
	t.Parallel()

	database, err := repository.Connect(
		"postgres://user:pass@invalid-host:5432/db?sslmode=disable", repository.Pool{MaxOpenConns: 5})
	require.Error(t, err)
	assert.Nil(t, database)
}
