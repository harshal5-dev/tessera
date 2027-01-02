package logger

import (
	"fmt"
	"io"
	"log/slog"
)

func New(out io.Writer, service, raw string) (*slog.Logger, error) {
	var level slog.Level
	if err := level.UnmarshalText([]byte(raw)); err != nil {
		return nil, fmt.Errorf("parse log level: %w", err)
	}

	opts := &slog.HandlerOptions{Level: level}
	handler := slog.NewJSONHandler(out, opts)
	return slog.New(handler).With("service", service), nil
}
