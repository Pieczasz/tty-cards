// Package repository is the GORM implementation of the internal/db contracts.
package repository

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Pool struct {
	MaxOpenConns int
	Verbose      bool
}

func Connect(dsn string, pool Pool) (*gorm.DB, error) {
	conn, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: newGormLogger(slog.Default(), pool.Verbose),
	})
	if err != nil {
		return nil, fmt.Errorf("connect to the database: %w", err)
	}

	sqlDB, err := conn.DB()
	if err != nil {
		return nil, fmt.Errorf("get sql.DB: %w", err)
	}

	sqlDB.SetMaxOpenConns(pool.MaxOpenConns)
	sqlDB.SetMaxIdleConns(min(10, pool.MaxOpenConns))
	sqlDB.SetConnMaxLifetime(time.Hour)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)

	return conn, nil
}

const slowQueryThreshold = 200 * time.Millisecond

type gormLogger struct {
	logger.Interface

	log     *slog.Logger
	verbose bool
}

func newGormLogger(log *slog.Logger, verbose bool) gormLogger {
	level := logger.Warn
	if verbose {
		level = logger.Info
	}
	return gormLogger{
		Interface: logger.NewSlogLogger(log, logger.Config{LogLevel: level, ParameterizedQueries: true}),
		log:       log,
		verbose:   verbose,
	}
}

func (l gormLogger) LogMode(level logger.LogLevel) logger.Interface {
	l.Interface = l.Interface.LogMode(level)
	l.verbose = level >= logger.Info
	return l
}

// As text: a pgx error handed over as a value holds a func, which the JSON handler cannot encode.
func (l gormLogger) Error(ctx context.Context, msg string, args ...any) {
	l.log.ErrorContext(ctx, fmt.Sprintf(msg, args...))
}

func (l gormLogger) Trace(ctx context.Context, begin time.Time, fc func() (sql string, rowsAffected int64), err error) {
	elapsed := time.Since(begin)
	level, msg := slog.LevelInfo, "query"
	switch {
	case err == nil && elapsed > slowQueryThreshold:
		level, msg = slog.LevelWarn, "slow query"
	case !l.verbose:
		return
	}
	if !l.log.Enabled(ctx, level) {
		return
	}
	sql, rows := fc()
	attrs := []slog.Attr{
		slog.Float64("duration_seconds", elapsed.Seconds()),
		slog.String("sql", sql),
		slog.Int64("rows", rows),
	}
	if err != nil {
		attrs = append(attrs, slog.String("error", err.Error()))
	}
	l.log.LogAttrs(ctx, level, msg, attrs...)
}

func (gormLogger) ParamsFilter(_ context.Context, sql string, _ ...any) (string, []any) {
	return sql, nil
}
