package middleware

import (
	"net/http"
	"tessera/internal/httpx"
	"uuid"
)

func identify(w http.ResponseWriter, r *http.Request) *http.Request {
	values := r.Header.Values("X-Request-Id")
	var id string

	if len(values) == 1 && len(values[0]) == 36 {
		raw := values[0]
		u, err := uuid.Parse(raw)

		if err == nil && u.String() == raw && u[6]>>4 == 4 && u[8]>>6 == 0b10 {
			id = raw
		}
	}
	if id == "" {
		id = uuid.NewV4().String()
	}

	w.Header().Set("X-Request-Id", id)
	return r.WithContext(httpx.WithRequestID(r.Context(), id))
}
