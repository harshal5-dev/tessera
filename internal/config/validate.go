package config

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

func (c Config) Validate() error {
	var errs []error

	switch c.App.Env {
	case EnvDevelopment, EnvProduction:
	default:
		errs = append(errs, fmt.Errorf(
			"config: APP_ENV must be %s or %s, got %q",
			EnvDevelopment, EnvProduction, c.App.Env,
		))
	}

	if strings.TrimSpace(c.App.Name) == "" {
		err := errors.New("config: APP_NAME must not be blank")
		errs = append(errs, err)
	}

	switch c.App.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, fmt.Errorf(
			"config: APP_LOG_LEVEL must be debug, info, "+
				"warn, or error, got %q",
			c.App.LogLevel,
		))
	}

	if c.HTTP.Port < 1 || c.HTTP.Port > 65535 {
		errs = append(errs, fmt.Errorf(
			"config: PORT must be between 1 and 65535, got %d",
			c.HTTP.Port,
		))
	}

	limits := []struct {
		name  string
		value time.Duration
	}{
		{"HTTP_HEADER_TIMEOUT", c.HTTP.ReadHeaderTimeout},
		{"HTTP_READ_TIMEOUT", c.HTTP.ReadTimeout},
		{"HTTP_WRITE_TIMEOUT", c.HTTP.WriteTimeout},
		{"HTTP_IDLE_TIMEOUT", c.HTTP.IdleTimeout},
		{"SHUTDOWN_TIMEOUT", c.HTTP.ShutdownTimeout},
	}

	for _, limit := range limits {
		if limit.value <= 0 {
			errs = append(errs, fmt.Errorf(
				"config: %s must be positive, got %s",
				limit.name, limit.value,
			))
		}
	}

	if strings.TrimSpace(c.Database.URL) == "" {
		errs = append(errs, errors.New("config: DATABASE_URL must not be blank"))
	}

	return errors.Join(errs...)
}
