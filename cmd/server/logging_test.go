package main

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
)

func alloyRegexp(t *testing.T, stage, argument string) *regexp.Regexp {
	t.Helper()
	conf, err := os.ReadFile("../../internal/config/alloy/config.alloy")
	require.NoError(t, err)
	_, block, found := strings.Cut(string(conf), stage+" {")
	require.True(t, found, "config.alloy has no %s", stage)
	quoted := regexp.MustCompile(argument + `\s*= (".*")`).FindStringSubmatch(block)
	require.NotNil(t, quoted)
	expression, err := strconv.Unquote(quoted[1])
	require.NoError(t, err)
	return regexp.MustCompile(expression)
}

func stderrOf(t *testing.T, write func()) string {
	t.Helper()
	read, stderr, err := os.Pipe()
	require.NoError(t, err)
	previousStderr, previousLogger := os.Stderr, slog.Default()
	os.Stderr = stderr
	t.Cleanup(func() {
		os.Stderr = previousStderr
		slog.SetDefault(previousLogger)
	})
	write()
	require.NoError(t, stderr.Close())
	out, err := io.ReadAll(read)
	require.NoError(t, err)
	return string(out)
}

//nolint:paralleltest // swaps stderr and the slog default
func TestInstallLogging_AlloyKeepsWhatOnlyStderrHas(t *testing.T) {
	duplicateOfOTLP := alloyRegexp(t, "stage.drop", "expression")
	startsAnEntry := alloyRegexp(t, "stage.multiline", "firstline")

	onlyOnStderr := stderrOf(t, func() {
		installLogging(slog.LevelInfo)
		otel.Handle(errors.New("collector is away"))
	})
	assert.Contains(t, onlyOnStderr, "collector is away")
	assert.NotRegexp(t, duplicateOfOTLP, onlyOnStderr, "Alloy drops the only copy")
	assert.Regexp(t, startsAnEntry, onlyOnStderr)

	onBoth := stderrOf(t, func() {
		installLogging(slog.LevelInfo)
		slog.Info("ssh session connected")
	})
	assert.Regexp(t, duplicateOfOTLP, onBoth, "Loki would store the record twice")
}

func TestAlloy_APanicDumpStartsItsOwnEntry(t *testing.T) {
	t.Parallel()
	startsAnEntry := alloyRegexp(t, "stage.multiline", "firstline")
	for _, first := range []string{
		"panic: runtime error: index out of range [3] with length 3",
		"fatal error: all goroutines are asleep - deadlock!",
		"Caught panic:\r",
	} {
		assert.Regexp(t, startsAnEntry, first)
	}
	assert.NotRegexp(t, startsAnEntry, "goroutine 7 [running]:")
}
