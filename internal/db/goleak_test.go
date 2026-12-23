package db_test

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/testutil"

	"go.uber.org/goleak"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(testutil.Suite{M: m})
}
