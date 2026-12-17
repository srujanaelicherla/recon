package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/srujanaelicherla/recon/internal/db"
	"github.com/srujanaelicherla/recon/internal/platform/config"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(context.Background(), log); err != nil {
		log.Error("migrate failed", "err", err.Error())
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.ValidateMigrate(); err != nil {
		return err
	}
	conn, err := pgx.Connect(ctx, cfg.MigrateDatabaseURL)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	if cfg.AppDBPassword != "" {
		if err := db.EnsureRoles(ctx, conn, cfg.AppDBPassword, cfg.WorkerDBPassword); err != nil {
			return err
		}
		log.Info("database roles ensured")
	}
	if err := db.ApplyMigrations(ctx, conn, cfg.MigrationsDir); err != nil {
		return err
	}
	log.Info("migrations applied", "dir", cfg.MigrationsDir)
	return nil
}
