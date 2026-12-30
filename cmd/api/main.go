package main

import (
	"encoding/json"
	"log"
	"net/http"
	"tessera/internal/config"
	"time"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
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

	mux.HandleFunc("GET /slow", func(w http.ResponseWriter, r *http.Request) {
		log.Print("slow request started")
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-timer.C:
			w.Header().Set("Content-Type", "text/plain")
			_, err := w.Write([]byte("finished\n"))
			if err != nil {
				log.Printf("slow response: %v", err)
			}
		case <-r.Context().Done():
			return
		}
	})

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

	if err := serve(srv, h.ShutdownTimeout); err != nil {
		log.Fatalf("server failed %v", err)
	}
	log.Print("server stopped cleanly")
}
