package middleware

import (
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"tessera/internal/httpx"
)

func handlePanic(log *slog.Logger, out *response, r *http.Request, v any) {
	if v == http.ErrAbortHandler {
		out.aborted = true
		panic(http.ErrAbortHandler)
	}

	id := httpx.RequestID(r.Context())
	log.ErrorContext(r.Context(), "handler panic",
		"request_id", id, "stack", string(debug.Stack()))

	if out.status != 0 {
		out.aborted = true
		panic(http.ErrAbortHandler)
	}

	out.Header().Del("Content-Length")
	out.Header().Del("Content-Encoding")
	out.Header().Del("Set-Cookie")
	out.Header().Del("Location")
	out.Header().Set("Cache-Control", "no-store")
	err := httpx.WriteError(out, r, errors.New("handler panic"))
	if err != nil {
		out.aborted = true
		log.Warn("panic response failed", "request_id", id)
		panic(http.ErrAbortHandler)
	}
}
