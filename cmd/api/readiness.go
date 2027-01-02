package main

import (
	"context"
	"log/slog"
	"net/http"
	"tessera/internal/httpx"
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

		body := map[string]string{"status": status}
		if err := httpx.WriteJSON(w, code, body); err != nil {
			slog.Warn("readiness response failed", "request_id", httpx.RequestID(r.Context()))
		}
	}
}
