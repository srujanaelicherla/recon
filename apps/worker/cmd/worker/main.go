package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/srujanaelicherla/recon/internal/db"
	"github.com/srujanaelicherla/recon/internal/imports"
	"github.com/srujanaelicherla/recon/internal/jobs"
	"github.com/srujanaelicherla/recon/internal/platform/config"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)
	if err := run(log); err != nil {
		log.Error("worker stopped", "err", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.ValidateWorker(); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	pool, err := db.Connect(ctx, cfg.WorkerDatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	workerID, err := jobs.NewWorkerID()
	if err != nil {
		return err
	}
	worker := &jobs.Worker{
		Store: &jobs.Store{Pool: pool},
		ID:    workerID,
		Log:   log,
		Handlers: map[string]jobs.Handler{
			jobs.KindPing:   jobs.Ping,
			jobs.KindImport: (&imports.Service{Pool: pool}).Job,
		},
	}
	log.Info("worker started", "worker", workerID)
	return worker.Run(ctx)
}
