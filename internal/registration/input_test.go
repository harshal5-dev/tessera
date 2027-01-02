package registration_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"tessera/internal/httpx"
	"tessera/internal/registration"
	"testing"
)

func TestRegistrationInput(t *testing.T) {
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	check := httpx.Handle(log, func(w http.ResponseWriter, r *http.Request) error {
		var in registration.Input
		if err := httpx.ReadJSONLimit(w, r, &in, 16<<10); err != nil {
			return err
		}
		if err := in.Validate(); err != nil {
			return err
		}
		return httpx.OK(w, map[string]string{"email": in.Email})
	})

	good := `{
			"fullName":"Ada",
			"email":" ADA@example.test ",
			"password":"demo-only-123"
	}`
	const jsonType = "application/json; charset=utf-8"

	for _, tc := range []struct {
		media, body string
		want        int
		contains    string
	}{
		{"text/plain", good, 415, "unsupported_media_type"},
		{jsonType, strings.Repeat("x", 16385), 413, "body_too_large"},
		{jsonType, good + "{}", 400, "invalid_json"},
		{jsonType, "{}", 422, `"fullName":"Use 1 to 100 characters."`},
		{jsonType, good, 200, `"email":"ada@example.test"`},
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.media)
		w := httptest.NewRecorder()
		check.ServeHTTP(w, r)
		body := w.Body.String()
		if w.Code != tc.want || !strings.Contains(body, tc.contains) ||
			strings.Contains(body, "demo-only-123") {
			t.Fatalf("response contract failed for status %d", tc.want)
		}
	}
}
