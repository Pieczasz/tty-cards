//go:build integration

package testutil

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const postgresImage = "postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5"

const containerStartupTimeout = 60 * time.Second

const (
	upMigrations   = "*.up.sql"
	downMigrations = "*.down.sql"
)

var (
	databases   atomic.Int64
	postgresDSN = sync.OnceValues(startPostgres)
)

var dockerMissingMarkers = []string{
	"cannot connect to the docker daemon",
	"is the docker daemon running",
	"docker daemon is not running",
	"rootless docker not found",
	"failed to find a viable docker provider",
}

func requireContainer(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	if dockerIsMissing(err) {
		skipUnlessCI(t, err)
	}
	t.Fatalf("start postgres container: %v", err)
}

func skipUnlessCI(t *testing.T, err error) {
	t.Helper()
	if os.Getenv("CI") != "" {
		t.Fatalf("CI must not skip the Postgres tests, and Docker is not available: %v", err)
	}
	t.Skipf("skipping test because Docker is not available or not running: %v", err)
}

func dockerIsMissing(err error) bool {
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "response from daemon") {
		return false
	}
	return slices.ContainsFunc(dockerMissingMarkers, func(marker string) bool {
		return strings.Contains(message, marker)
	})
}

func SetupTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	gormDB := SetupEmptyTestDB(t)

	runMigrations(t, gormDB, upMigrations)
	runMigrations(t, gormDB, downMigrations)
	runMigrations(t, gormDB, upMigrations)

	return gormDB
}

func SetupEmptyTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	gormDB, err := gorm.Open(gormpostgres.Open(PostgresDSN(t)), &gorm.Config{
		Logger:      logger.Default.LogMode(logger.Silent),
		QueryFields: true,
	})
	if err != nil {
		t.Fatalf("connect to database: %v", err)
	}

	t.Cleanup(func() { closePool(t, gormDB) })
	return gormDB
}

func closePool(t *testing.T, gormDB *gorm.DB) {
	t.Helper()
	sqlDB, err := gormDB.DB()
	if err != nil {
		t.Errorf("reach the sql.DB for teardown: %v", err)
		return
	}
	if err := sqlDB.Close(); err != nil {
		t.Errorf("close the database pool: %v", err)
	}
}

func PostgresDSN(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping DB integration test in short mode")
	}

	if _, err := testcontainers.ProviderDocker.GetProvider(); err != nil {
		skipUnlessCI(t, err)
	}

	server := sharedServer(t)
	return createDatabase(t, server, fmt.Sprintf("test_%d", databases.Add(1)))
}

func createDatabase(t *testing.T, server, name string) string {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), server)
	if err != nil {
		t.Fatalf("connect to postgres: %v", err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	if _, err := conn.Exec(t.Context(), "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database %s: %v", name, err)
	}
	dsn, err := url.Parse(server)
	if err != nil {
		t.Fatalf("parse postgres connection string: %v", err)
	}
	dsn.Path = "/" + name
	return dsn.String()
}

// Outlives the test that starts it: Suite stops it, or testcontainers' reaper once the test binary has ended.
func sharedServer(t *testing.T) string {
	t.Helper()
	dsn, err := postgresDSN()
	requireContainer(t, err)
	return dsn
}

func startPostgres() (string, error) {
	ctx := context.Background()
	container, err := tcpostgres.Run(ctx,
		postgresImage,
		tcpostgres.WithDatabase("test"),
		tcpostgres.WithUsername("user"),
		tcpostgres.WithPassword("password"),
		testcontainers.WithCmdArgs("-c", "max_connections=500"),
		// The ready log line can precede the host port mapping, and then ConnectionString fails with "port not found".
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(containerStartupTimeout),
			wait.ForListeningPort("5432/tcp").WithStartupTimeout(containerStartupTimeout),
		),
	)
	if err != nil {
		return "", fmt.Errorf("run postgres: %w", err)
	}
	stopPostgres = func() { _ = container.Terminate(ctx) }
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return "", fmt.Errorf("get postgres connection string: %w", err)
	}
	return dsn, nil
}

func migrationsInApplyOrder(t *testing.T, pattern string) []string {
	t.Helper()
	steps, err := fs.Glob(db.Migrations, "migrations/"+pattern)
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	slices.Sort(steps)
	if pattern == downMigrations {
		slices.Reverse(steps)
	}
	return steps
}

func runMigrations(t *testing.T, gormDB *gorm.DB, pattern string) {
	t.Helper()
	for _, step := range migrationsInApplyOrder(t, pattern) {
		sql, err := db.Migrations.ReadFile(step)
		if err != nil {
			t.Fatalf("read migration %s: %v", step, err)
		}
		if err := gormDB.Exec(string(sql)).Error; err != nil {
			t.Fatalf("apply migration %s: %v", step, err)
		}
	}
}
