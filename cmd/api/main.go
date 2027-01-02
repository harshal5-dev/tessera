package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"tessera/internal/config"
	"tessera/internal/database"
	"tessera/internal/httpx"
	"tessera/internal/logger"
	"tessera/internal/middleware"
	"tessera/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server failed", "error_type", fmt.Sprintf("%T", err))
		os.Exit(1)
	}
	slog.Info("server stopped cleanly")
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	appLog, err := logger.New(os.Stdout, cfg.App.Name, cfg.App.LogLevel)
	if err != nil {
		return err
	}
	slog.SetDefault(appLog)

	ctx := context.Background()
	pool, err := database.Open(ctx, cfg.Database.URL)
	if err != nil {
		return err
	}
	defer pool.Close()

	st := store.New(pool)
	if err := st.Ping(ctx); err != nil {
		appLog.Warn("database unavailable at startup")
	} else {
		appLog.Info("database connected")
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body := map[string]string{"status": "ok"}

		if err := httpx.WriteJSON(w, http.StatusOK, body); err != nil {
			slog.Warn("health response failed",
				"request_id", httpx.RequestID(r.Context()))
		}
	})

	mux.HandleFunc("GET /version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body := map[string]string{"version": "v1"}

		if err := json.NewEncoder(w).Encode(body); err != nil {
			log.Printf("Write version response: %v", err)
		}
	})

	mux.HandleFunc("GET /readyz", readiness(st))

	handler := middleware.Chain(mux, middleware.Observe(appLog), middleware.NoStore)

	addr := cfg.HTTP.Addr()
	h := cfg.HTTP
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: h.ReadHeaderTimeout,
		MaxHeaderBytes:    64 << 10,
		ReadTimeout:       h.ReadTimeout,
		WriteTimeout:      h.WriteTimeout,
		IdleTimeout:       h.IdleTimeout,
	}

	appLog.Info("starting HTTP server",
		"addr", srv.Addr,
		"env", cfg.App.Env,
		"read_timeout", h.ReadTimeout.String(),
		"write_timeout", h.WriteTimeout.String(),
	)

	return serve(srv, h.ShutdownTimeout)
}
