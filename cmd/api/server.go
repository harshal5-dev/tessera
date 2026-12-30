package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func serve(srv *http.Server, grace time.Duration) error {
	singles, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("listen: %w", err)
	case <-singles.Done():
		stop()
		log.Printf("draining requests for up to %s", grace)
	}

	ctx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()

	shutdownErr := srv.Shutdown(ctx)
	if shutdownErr != nil {
		log.Printf("shutdown failed, forcing close: %v", shutdownErr)
		shutdownErr = errors.Join(shutdownErr, srv.Close())
	}

	err := <-serveErr
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}

	return errors.Join(shutdownErr, err)
}
