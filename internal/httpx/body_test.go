package httpx

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnknownLengthLimit(t *testing.T) {
	for _, input := range []string{"1234", "12345"} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(input))
		r.ContentLength = -1
		w := httptest.NewRecorder()
		data, err := readBody(w, r, 4)
		if len(input) == 4 {
			if err != nil || string(data) != input {
				t.Fatal("exactly four bytes should be accepted")
			}
		} else if !errors.Is(err, errTooBig) {
			t.Fatalf("expected size error, got %v", err)
		}
	}
}
