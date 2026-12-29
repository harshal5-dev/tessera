package main

import (
	"encoding/json"
	"log"
	"net/http"
	"tessera/internal/config"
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

	log.Printf("%s listening on %s (env=%s, log_level=%s)",
		cfg.App.Name, cfg.HTTP.Addr(),
		cfg.App.Env, cfg.App.LogLevel)
	addr := cfg.HTTP.Addr()
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("server failed %v", err)
	}

}
