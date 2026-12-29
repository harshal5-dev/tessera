package config

import (
	"errors"
	"fmt"
	"strings"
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

	return errors.Join(errs...)
}
