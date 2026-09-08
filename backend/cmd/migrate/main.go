// Command migrate applies the schema without starting the API.
//
// The API migrates on boot, which is right for deployment and wrong for
// everything else. The synthetic generator needs a schema before there is
// anything to serve; a failed migration during development should print the
// statement that failed rather than one line of "migration failed" among the
// startup logs; and CI wants to know the migrations apply and roll back
// without waiting for a server to bind a port.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"beauty-ai/internal/config"
	"beauty-ai/internal/db"
	"beauty-ai/internal/logger"
)

func main() {
	os.Exit(run())
}

func run() int {
	var down bool
	flag.BoolVar(&down, "down", false, "roll back the most recent migration")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "load config:", err)
		return 1
	}

	log := logger.Init(logger.Config{
		Level:   cfg.App.LogLevel,
		Service: "migrate",
		Env:     cfg.App.Env,
	})
	defer func() { _ = log.Sync() }()

	ctx := context.Background()

	pool, err := db.NewPool(ctx, cfg.Database.URL())
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect:", err)
		return 1
	}
	defer pool.Close()

	if down {
		if err := db.MigrateDown(ctx, cfg.Database.URL()); err != nil {
			fmt.Fprintln(os.Stderr, "rollback:", err)
			return 1
		}
		fmt.Println("rolled back one migration")
		return 0
	}

	if err := db.Migrate(ctx, pool, cfg.Database.URL(), log); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		return 1
	}

	fmt.Println("schema is up to date")
	return 0
}
