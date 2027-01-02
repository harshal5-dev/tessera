package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecovery(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /invites/{token}", func(w http.ResponseWriter,
		r *http.Request) {
		panic("private-panic-value")
	})
	handler := Chain(mux, Observe(log), NoStore)
	r := httptest.NewRequest("GET", "/invites/private-token", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	id := w.Header().Get("X-Request-Id")
	body, output := w.Body.String(), logs.String()
	if w.Code != 500 || id == "" || !strings.Contains(body, id) ||
		!strings.Contains(body, `"code":"internal_error"`) ||
		strings.Contains(body, "stack") {
		t.Fatal("unsafe or uncorrelated response")
	}
	if strings.Contains(body+output, "private-") ||
		!strings.Contains(output, `"status":500`) ||
		!strings.Contains(output, id) ||
		!strings.Contains(output, `"stack":`) ||
		strings.Count(output, "request completed") != 1 {
		t.Fatal("check redaction, status and access count")
	}
}

func TestPanicAfterCommit(t *testing.T) {
	log := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	h := Chain(http.HandlerFunc(func(w http.ResponseWriter,
		r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		panic("after commit")
	}), Observe(log))
	w := httptest.NewRecorder()
	defer func() {
		if recover() != http.ErrAbortHandler ||
			w.Code != 201 || w.Body.Len() != 0 {
			t.Fatal("expected abort without a second response")
		}
	}()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
}
