//go:build integration

package main

import (
	"os"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/testutil"
)

func TestMain(m *testing.M) {
	os.Exit(testutil.Suite{M: m}.Run())
}
