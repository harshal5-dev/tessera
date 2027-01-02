package middleware

import (
	"log/slog"
	"net/http"
	"tessera/internal/httpx"
	"time"
)

func Observe(log *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			started := time.Now()

			out := &response{ResponseWriter: w}
			defer func() {
				code := out.status
				if code == 0 && !out.aborted {
					code = http.StatusOK
				}
				route := r.Pattern

				if route == "" {
					route = "unmatched"
				}
				log.InfoContext(r.Context(), "request completed",
					"request_id", httpx.RequestID(r.Context()),
					"method", r.Method, "route", route, "status", code,
					"duration_ms", time.Since(started).Milliseconds(),
					"aborted", out.aborted,
				)
			}()

			defer func() {
				if v := recover(); v != nil {
					handlePanic(log, out, r, v)
				}
			}()

			r = identify(out, r)
			next.ServeHTTP(out, r)
		})
	}
}
