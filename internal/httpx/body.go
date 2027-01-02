package httpx

import (
	"errors"
	"fmt"
	"io"
	"net/http"
)

const MaxJSONBytes = 1 << 20

func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	if limit <= 0 || limit > MaxJSONBytes {
		return nil, errors.New("invalid JSON limit")
	}
	if r.ContentLength > limit {
		return nil, errTooBig
	}

	body := http.MaxBytesReader(w, r.Body, limit)
	defer body.Close()

	data, err := io.ReadAll(body)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return nil, errTooBig
	}
	if err != nil {
		return nil, fmt.Errorf("read request: %w", err)
	}

	return data, nil
}
