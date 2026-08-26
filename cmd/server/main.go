package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/audit"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/bootstrap"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/clock"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/config"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/httpapi"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/service"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/storage/sqlite"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/worker"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	rootCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	store, err := sqlite.Open(rootCtx, cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer store.Close()
	c := clock.Real{}
	identity := service.NewIdentity(store, c, cfg.SessionTTL)
	if err = bootstrap.EnsureAccounts(rootCtx, identity, cfg.BootstrapPassword); err != nil {
		return err
	}
	collections := service.NewCollection(store, c)
	annotations := service.NewAnnotation(store, c)
	analysis := service.NewAnalysis(store, c, cfg.WorkerMaxAttempts)
	api := httpapi.New(store, identity, collections, annotations, analysis, audit.New(store), logger)
	runner := worker.New(store, c, worker.LiteraryProcessor{}, "server-worker", cfg.WorkerInterval, cfg.WorkerLease, logger)
	workerCtx, cancelWorker := context.WithCancel(rootCtx)
	defer cancelWorker()
	go func() {
		if runErr := runner.Run(workerCtx); runErr != nil && !errors.Is(runErr, context.Canceled) {
			logger.Error("worker stopped", "error", runErr)
		}
	}()
	httpServer := &http.Server{Addr: cfg.Address, Handler: api.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	errCh := make(chan error, 1)
	go func() { logger.Info("server listening", "address", cfg.Address); errCh <- httpServer.ListenAndServe() }()
	select {
	case <-rootCtx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cancelWorker()
		return httpServer.Shutdown(shutdownCtx)
	case err = <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
