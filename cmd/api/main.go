package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"tessera/internal/config"
	"tessera/internal/database"
	"tessera/internal/store"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("server failed: %v", err)
	}
	log.Print("server stopped cleanly")
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx := context.Background()
	pool, err := database.Open(ctx, cfg.Database.URL)
	if err != nil {
		return err
	}
	defer pool.Close()

	st := store.New(pool)
	if err := st.Ping(ctx); err != nil {
		log.Print("database unavailable at startup")
	} else {
		log.Print("database connected")
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body := map[string]string{"status": "ok"}

		if err := json.NewEncoder(w).Encode(body); err != nil {
			log.Printf("Write health response: %v", err)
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

	addr := cfg.HTTP.Addr()
	h := cfg.HTTP
	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: h.ReadHeaderTimeout,
		ReadTimeout:       h.ReadTimeout,
		WriteTimeout:      h.WriteTimeout,
		IdleTimeout:       h.IdleTimeout,
	}

	log.Printf("%s on %s (env=%s, log_level=%s)",
		cfg.App.Name, srv.Addr, cfg.App.Env, cfg.App.LogLevel)
	log.Printf("header=%s read=%s write=%s idle=%s",
		srv.ReadHeaderTimeout, srv.ReadTimeout,
		srv.WriteTimeout, srv.IdleTimeout)

	return serve(srv, h.ShutdownTimeout)
}
