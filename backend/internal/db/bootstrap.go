package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"go.uber.org/zap"
)

const waitTimeout = 60 * time.Second

func Migrate(ctx context.Context, pool *pgxpool.Pool, dbURL string, log *zap.Logger) error {
	if err := waitForDatabase(ctx, pool, log); err != nil {
		return fmt.Errorf("database never became reachable: %w", err)
	}

	goose.SetBaseFS(Migrations)
	goose.SetLogger(goose.NopLogger())

	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("set dialect: %w", err)
	}

	sqlDB, err := goose.OpenDBWithDriver("pgx", dbURL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = sqlDB.Close() }()

	if err := goose.Up(sqlDB, "migrations"); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}

	log.Info("schema is up to date")
	return nil
}

// MigrateDown rolls back the most recent migration.
//
// Only ever run by hand. It exists because a migration whose Down section is
// never executed is a Down section that does not work, and finding that out
// during an incident is finding it out too late.
func MigrateDown(ctx context.Context, dbURL string) error {
	goose.SetBaseFS(Migrations)
	goose.SetLogger(goose.NopLogger())

	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("set dialect: %w", err)
	}

	sqlDB, err := goose.OpenDBWithDriver("pgx", dbURL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = sqlDB.Close() }()

	if err := goose.Down(sqlDB, "migrations"); err != nil {
		return fmt.Errorf("roll back: %w", err)
	}

	return nil
}

func waitForDatabase(ctx context.Context, pool *pgxpool.Pool, log *zap.Logger) error {
	deadline := time.Now().Add(waitTimeout)

	for attempt := 1; ; attempt++ {
		if err := pool.Ping(ctx); err == nil {
			return nil
		} else if time.Now().After(deadline) {
			return fmt.Errorf("after %s: %w", waitTimeout, err)
		}

		if attempt == 1 {
			log.Info("waiting for the database")
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
