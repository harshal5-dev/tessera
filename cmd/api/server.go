package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func serve(srv *http.Server, grace time.Duration) error {
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("listen: %w", err)
	case <-signals.Done():
		stop()
		slog.Info("draining requests", "grace", grace.String())
	}

	ctx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()

	shutdownErr := srv.Shutdown(ctx)
	if shutdownErr != nil {
		slog.Error("shutdown failed, forcing close")
		shutdownErr = errors.Join(shutdownErr, srv.Close())
	}

	err := <-serveErr
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}

	return errors.Join(shutdownErr, err)
}
