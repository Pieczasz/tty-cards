package repository_test

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/repository"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//nolint:paralleltest // captures the slog default
func TestConnect_LeavesItsFailureToTheCallerToLog(t *testing.T) {
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	var logs bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))

	database, err := repository.Connect(
		"postgres://user:pass@127.0.0.1:1/db?sslmode=disable", repository.Pool{MaxOpenConns: 5})
	require.Error(t, err)
	assert.Nil(t, database)
	assert.Empty(t, logs.String())
}
