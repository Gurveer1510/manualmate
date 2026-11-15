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

	"manualmate/internal/ai"
	"manualmate/internal/config"
	"manualmate/internal/httpapi"
	"manualmate/internal/ingest"
	"manualmate/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("startup failed", "error", err)
		os.Exit(1)
	}
}
func run() error {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		c := http.Client{Timeout: 3 * time.Second}
		r, err := c.Get("http://127.0.0.1:8080/healthz")
		if err != nil {
			return err
		}
		defer r.Body.Close()
		if r.StatusCode != 200 {
			return errors.New("unhealthy")
		}
		return nil
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(c.UploadDir, 0700); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 20*time.Second)
	db, err := store.Open(startup, c.DatabaseURL)
	cancel()
	if err != nil {
		return err
	}
	defer db.DB.Close()
	// A single process owns the import queue on this small deployment.
	lock, err := db.DB.Acquire(ctx)
	if err != nil {
		return err
	}
	defer lock.Release()
	var acquired bool
	if err = lock.QueryRow(ctx, "SELECT pg_try_advisory_lock(7712403)").Scan(&acquired); err != nil {
		return err
	}
	if !acquired {
		return errors.New("another ManualMate instance is already using this database")
	}
	if err = db.Recover(ctx); err != nil {
		return err
	}
	model := ai.New(c)
	gate := make(chan struct{}, 1)
	worker := &ingest.Worker{Store: db, AI: model, Gate: gate}
	workerDone := make(chan struct{})
	go func() { defer close(workerDone); worker.Run(ctx) }()
	app, err := httpapi.New(c, db, model, gate)
	if err != nil {
		stop()
		<-workerDone
		return err
	}
	srv := &http.Server{Addr: c.Addr, Handler: app.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 60 * time.Second, WriteTimeout: 180 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	errCh := make(chan error, 1)
	go func() {
		slog.Info("ManualMate started", "address", c.Addr, "provider", c.Provider)
		errCh <- srv.ListenAndServe()
	}()
	select {
	case err = <-errCh:
		stop()
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
	<-workerDone
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
