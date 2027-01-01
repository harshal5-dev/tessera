package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
)

type pinger interface {
	Ping(context.Context) error
}

func readiness(db pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := http.StatusOK
		status := "ready"

		if err := db.Ping(r.Context()); err != nil {
			code = http.StatusServiceUnavailable
			status = "not_ready"
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(code)

		body := map[string]string{"status": status}
		if err := json.NewEncoder(w).Encode(body); err != nil {
			log.Printf("write readiness response: %v", err)
		}
	}
}
