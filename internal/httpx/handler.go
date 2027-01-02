package httpx

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
)

type Endpoint func(http.ResponseWriter, *http.Request) error

func WriteError(w http.ResponseWriter, r *http.Request, err error) error {
	status, p := classify(err)
	return sendProblem(w, r, status, p)
}

func sendProblem(w http.ResponseWriter, r *http.Request, status int, p problem) error {
	p.RequestID = RequestID(r.Context())
	return WriteJSON(w, status, map[string]problem{"error": p})
}

func Handle(log *slog.Logger, fn Endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := fn(w, r)
		if err == nil {
			return
		}

		reqLog := log.With("request_id", RequestID(r.Context()))
		var sent *writeFailure
		if errors.As(err, &sent) {
			reqLog.Warn("response write failed")
			return
		}

		status, p := classify(err)
		if status >= 500 {
			reqLog.Error("handle failed", "error_type", fmt.Sprintf("%T", err))
		}
		if err := sendProblem(w, r, status, p); err != nil {
			reqLog.Warn("error response write failed")
		}
	}
}
