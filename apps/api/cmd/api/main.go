package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/srujanaelicherla/recon/internal/allocate"
	"github.com/srujanaelicherla/recon/internal/api"
	"github.com/srujanaelicherla/recon/internal/apikeys"
	"github.com/srujanaelicherla/recon/internal/auth"
	"github.com/srujanaelicherla/recon/internal/billing"
	"github.com/srujanaelicherla/recon/internal/db"
	"github.com/srujanaelicherla/recon/internal/demo"
	"github.com/srujanaelicherla/recon/internal/imports"
	"github.com/srujanaelicherla/recon/internal/jobs"
	"github.com/srujanaelicherla/recon/internal/matching"
	"github.com/srujanaelicherla/recon/internal/notify"
	"github.com/srujanaelicherla/recon/internal/platform/config"
	"github.com/srujanaelicherla/recon/internal/platform/httpx"
	"github.com/srujanaelicherla/recon/internal/platform/limit"
	"github.com/srujanaelicherla/recon/internal/reports"
	"github.com/srujanaelicherla/recon/internal/workspaces"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)
	if err := run(log); err != nil {
		log.Error("api stopped", "err", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.ValidateAPI(); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	tokens := &auth.Tokens{
		Mode:      cfg.AuthMode,
		Secret:    []byte(cfg.HMACSecret),
		Issuer:    cfg.JWTIssuer,
		Audience:  cfg.JWTAudience,
		AccessTTL: cfg.AccessTokenTTL,
		JWKSURL:   cfg.JWKSURL,
	}
	server := &api.Server{
		Log:  log,
		Pool: pool,
		Auth: &auth.Service{
			Pool:       pool,
			Tokens:     tokens,
			BcryptCost: 12,
			RefreshTTL: cfg.RefreshTokenTTL,
		},
		Tokens:     tokens,
		Workspaces: &workspaces.Service{Pool: pool},
		Billing:    &billing.Service{Pool: pool},
		Imports:    &imports.Service{Pool: pool},
		Matching:   &matching.Service{Pool: pool, Allocate: &allocate.Service{Pool: pool}},
		Allocate:   &allocate.Service{Pool: pool},
		Reports:    &reports.Service{Pool: pool},
		Demo: &demo.Service{
			Workspaces: &workspaces.Service{Pool: pool},
			Billing:    &billing.Service{Pool: pool},
			Imports:    &imports.Service{Pool: pool},
		},
		Keys:       &apikeys.Service{Pool: pool},
		Notify:     &notify.Service{Pool: pool},
		AuthMode:   cfg.AuthMode,
		CORSOrigin: cfg.CORSOrigin,
		Limiter:    &limit.Limiter{Limit: 20, Window: time.Minute},
		Jobs:       embeddedWorker(ctx, log, cfg),
	}
	addr := cfg.HTTPAddr
	if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
		addr = ":" + port
	}
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	log.Info("api listening", "addr", addr, "auth_mode", cfg.AuthMode, "app_env", cfg.AppEnv)
	err = httpx.Run(ctx, httpServer, cfg.ShutdownTimeout)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	log.Info("api shut down")
	return nil
}

// embeddedWorker runs queued import jobs inside the API process when a paused
// host cannot keep a second process awake. Local and CI leave this unset and
// keep the separate worker.
func embeddedWorker(ctx context.Context, log *slog.Logger, cfg config.Config) *jobs.Worker {
	if os.Getenv("DRAIN_JOBS") != "1" || cfg.WorkerDatabaseURL == "" {
		return nil
	}
	if err := cfg.ValidateWorker(); err != nil {
		log.Error("embedded worker disabled", "err", err.Error())
		return nil
	}
	pool, err := db.Connect(ctx, cfg.WorkerDatabaseURL)
	if err != nil {
		log.Error("embedded worker disabled", "err", err.Error())
		return nil
	}
	workerID, err := jobs.NewWorkerID()
	if err != nil {
		pool.Close()
		log.Error("embedded worker disabled", "err", err.Error())
		return nil
	}
	log.Info("embedded worker ready", "worker", workerID)
	return &jobs.Worker{
		Store: &jobs.Store{Pool: pool},
		ID:    workerID,
		Log:   log,
		Handlers: map[string]jobs.Handler{
			jobs.KindPing:   jobs.Ping,
			jobs.KindImport: (&imports.Service{Pool: pool}).Job,
		},
	}
}
