package repository

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

const (
	pgSerializationFailureCode = "40001"
	pgDeadlockDetectedCode     = "40P01"
	pgTooManyConnectionsCode   = "53300"
	txAttempts                 = 3
	firstReconnectWait         = 250 * time.Millisecond
	maxReconnectWait           = 2 * time.Second
)

func isRetryableAbort(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && (pgErr.Code == pgSerializationFailureCode || pgErr.Code == pgDeadlockDetectedCode)
}

// Postgres restarting or full: the shutdown, "starting up" and connection-exception classes, or no answer at all.
func isLostConnection(err error) bool {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return strings.HasPrefix(pgErr.Code, "57P") || strings.HasPrefix(pgErr.Code, "08") || pgErr.Code == pgTooManyConnectionsCode
	}
	_, refused := errors.AsType[*pgconn.ConnectError](err)
	_, network := errors.AsType[net.Error](err)
	return refused || network || errors.Is(err, driver.ErrBadConn) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
}

// fn may run more than once, so it must reset any state it keeps across attempts.
func transactRetrying(ctx context.Context, conn *gorm.DB, fn func(tx *gorm.DB) error) error {
	aborts, wait := 0, firstReconnectWait
	for {
		committing, err := transactOnce(ctx, conn, fn)
		switch {
		case isRetryableAbort(err) && aborts < txAttempts-1:
			aborts++
			slog.WarnContext(ctx, "transaction aborted by postgres; retrying", "error", err, "attempt", aborts)
		// Once COMMIT was sent its outcome is unknown, and a repeat could record the match twice.
		case !committing && isLostConnection(err) && sleepCtx(ctx, wait):
			slog.WarnContext(ctx, "lost postgres before commit; retrying", "error", err, "waited", wait)
			wait = min(2*wait, maxReconnectWait)
		default:
			return err
		}
	}
}

func transactOnce(ctx context.Context, conn *gorm.DB, fn func(tx *gorm.DB) error) (committing bool, err error) {
	err = conn.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		fnErr := fn(tx)
		committing = fnErr == nil
		return fnErr
	})
	return committing, err //nolint:wrapcheck // the caller names the write
}

func sleepCtx(ctx context.Context, d time.Duration) (slept bool) {
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}
