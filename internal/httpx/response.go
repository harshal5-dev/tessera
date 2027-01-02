package httpx

import (
	"encoding/json"
	"fmt"
	"net/http"
)

type writeFailure struct{ cause error }

type item struct {
	Data any `json:"data"`
}

type Page struct {
	NextCursor *string `json:"nextCursor"`
	HasMore    bool    `json:"hasMore"`
}

func (e *writeFailure) Error() string { return "response write failed" }
func (e *writeFailure) Unwrap() error { return e.cause }

func WriteJSON(w http.ResponseWriter, status int, body any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode response: %w", err)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if _, err := w.Write(append(data, '\n')); err != nil {
		return &writeFailure{cause: err}
	}

	return nil
}

func OK(w http.ResponseWriter, data any) error {
	return WriteJSON(w, http.StatusOK, item{Data: data})
}

func Created(w http.ResponseWriter, data any) error {
	return WriteJSON(w, http.StatusCreated, item{Data: data})
}
func NoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

func Paginated[T any](w http.ResponseWriter, rows []T, next *string) error {
	if rows == nil {
		rows = []T{}
	}
	result := struct {
		Data []T  `json:"data"`
		Page Page `json:"page"`
	}{
		Data: rows,
		Page: Page{NextCursor: next, HasMore: next != nil},
	}

	return WriteJSON(w, http.StatusOK, result)
}
