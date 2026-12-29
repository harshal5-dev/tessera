package config

import (
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	cfg := Config{
		App: AppConfig{
			Env:      EnvDevelopment,
			Name:     "tessera",
			LogLevel: "info",
		},
		HTTP: HTTPConfig{
			Port: 8080,
		},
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
