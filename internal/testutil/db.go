//go:build integration

package testutil

import (
	"context"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"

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
		t.Skipf("skipping test because Docker is not available or not running: %v", err)
	}
	t.Fatalf("start postgres container: %v", err)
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
		Logger: logger.Default.LogMode(logger.Silent),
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
		t.Skipf("skipping test because Docker provider is not available: %v", err)
	}

	postgresContainer := startPostgres(t)
	connStr, err := postgresContainer.ConnectionString(t.Context(), "sslmode=disable")
	if err != nil {
		t.Fatalf("get postgres connection string: %v", err)
	}
	return connStr
}

func startPostgres(t *testing.T) *tcpostgres.PostgresContainer {
	t.Helper()
	postgresContainer, err := tcpostgres.Run(t.Context(),
		postgresImage,
		tcpostgres.WithDatabase("test"),
		tcpostgres.WithUsername("user"),
		tcpostgres.WithPassword("password"),
		// The ready log line can precede the host port mapping, and then ConnectionString fails with "port not found".
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(containerStartupTimeout),
			wait.ForListeningPort("5432/tcp").WithStartupTimeout(containerStartupTimeout),
		),
	)
	requireContainer(t, err)

	t.Cleanup(func() {
		// t.Context() is already cancelled by the time cleanups run.
		if err := postgresContainer.Terminate(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("terminate container: %v", err)
		}
	})
	return postgresContainer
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
