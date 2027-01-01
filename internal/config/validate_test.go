package config

import (
	"strings"
	"testing"
	"time"
)

func TestValidate(t *testing.T) {
	cfg := Config{
		App: AppConfig{
			Env:      EnvDevelopment,
			Name:     "tessera",
			LogLevel: "info",
		},
		HTTP: HTTPConfig{
			Port:              8080,
			ReadHeaderTimeout: time.Second,
			ReadTimeout:       time.Second,
			WriteTimeout:      time.Second,
			IdleTimeout:       time.Second,
			ShutdownTimeout:   time.Second,
		},
		Database: DatabaseConfig{URL: localDatabaseURL},
	}

	for _, tc := range []struct {
		port      int
		wantError bool
	}{
		{0, true}, {1, false}, {65535, false}, {65536, true},
	} {
		candidate := cfg
		candidate.HTTP.Port = tc.port
		err := candidate.Validate()

		if (err != nil) != tc.wantError {
			t.Errorf("port %d: error = %v, wantError %v",
				tc.port, err, tc.wantError)
		}
	}

	cfg.App.Name = "   "
	cfg.App.LogLevel = "verbose"
	err := cfg.Validate()

	if err == nil || !strings.Contains(err.Error(), "APP_NAME") || !strings.Contains(err.Error(), "APP_LOG_LEVEL") {
		t.Errorf("expected name and level errors, got %v", err)
	}
}

func TestRejectZeroShutdownTimeout(t *testing.T) {
	_, err := load(t.TempDir(), map[string]string{
		"APP_NAME":         "tessera",
		"SHUTDOWN_TIMEOUT": "0s",
	})

	if err == nil || !strings.Contains(err.Error(), "SHUTDOWN_TIMEOUT") {
		t.Fatalf("expected shutdown timeout error, got %v", err)
	}
}
