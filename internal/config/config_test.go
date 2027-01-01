package config

import (
	"strings"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	// Only APP_NAME is required.
	values := map[string]string{"APP_NAME": "tessera"}
	cfg, err := load(t.TempDir(), values)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.App.Env != EnvDevelopment {
		t.Errorf("Env = %q, want %s", cfg.App.Env, EnvDevelopment)
	}
	if cfg.App.Name != "tessera" {
		t.Errorf("Name = %q, want tessera", cfg.App.Name)
	}
	if cfg.App.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want info", cfg.App.LogLevel)
	}
	if cfg.HTTP.Port != 8080 {
		t.Errorf("Port = %d, want 8080", cfg.HTTP.Port)
	}
	if cfg.HTTP.Addr() != ":8080" {
		t.Errorf("Addr() = %q, want :8080", cfg.HTTP.Addr())
	}
}

func TestLoadInvalidConfig(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "missing APP_NAME",
			env:  map[string]string{},
			want: "APP_NAME",
		},
		{
			name: "empty string APP_NAME",
			env:  map[string]string{"APP_NAME": ""},
			want: "APP_NAME",
		},
		{
			name: "blank APP_NAME",
			env:  map[string]string{"APP_NAME": " "},
			want: "APP_NAME",
		},
		{
			name: "invalid APP_ENV test not supported",
			env: map[string]string{
				"APP_NAME": "tessera",
				"APP_ENV":  "test",
			},
			want: "APP_ENV",
		},
		{
			name: "invalid PORT",
			env: map[string]string{
				"APP_NAME": "tessera",
				"PORT":     "abc",
			},
			want: "",
		},
		{
			name: "PORT too large",
			env: map[string]string{
				"APP_NAME": "tessera",
				"PORT":     "70000",
			},
			want: "PORT",
		},
		{
			name: "invalid LOG_LEVEL",
			env: map[string]string{
				"APP_NAME":      "tessera",
				"APP_LOG_LEVEL": "verbose",
			},
			want: "APP_LOG_LEVEL",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := load(t.TempDir(), tt.env)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if tt.want != "" &&
				!strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want %q",
					err, tt.want)
			}
		})
	}
}

func TestDevelopmentLoadsDotEnv(t *testing.T) {
	dir := t.TempDir()
	content := "APP_ENV=development\n" +
		"APP_NAME=from-env\n" +
		"PORT=7000\n" +
		"APP_LOG_LEVEL=warn\n"
	writeEnvFile(t, dir, ".env", content)
	cfg, err := load(dir, map[string]string{})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.App.Env != EnvDevelopment {
		t.Errorf("Env = %q, want development", cfg.App.Env)
	}
	if cfg.App.Name != "from-env" {
		t.Errorf("Name = %q, want from-env", cfg.App.Name)
	}
	if cfg.HTTP.Port != 7000 {
		t.Errorf("Port = %d, want 7000", cfg.HTTP.Port)
	}
	if cfg.App.LogLevel != "warn" {
		t.Errorf("LogLevel = %q, want warn", cfg.App.LogLevel)
	}
}

func TestProductionSkipsDotEnv(t *testing.T) {
	dir := t.TempDir()
	content := "NOT_VALID_LINE\n" +
		"APP_NAME=from-env\n" +
		"PORT=7000\n"
	writeEnvFile(t, dir, ".env", content)
	cfg, err := load(dir, map[string]string{
		"APP_ENV":      EnvProduction,
		"APP_NAME":     "prod-tessera",
		"DATABASE_URL": "postgres://db.example.invalid/tessera",
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.App.Name != "prod-tessera" {
		t.Errorf("Name = %q, want prod-tessera", cfg.App.Name)
	}
	if cfg.HTTP.Port != 8080 {
		t.Errorf("Port = %d, want 8080", cfg.HTTP.Port)
	}
}

func TestOSEnvWinsOverDotEnv(t *testing.T) {
	dir := t.TempDir()
	writeEnvFile(t, dir, ".env", "APP_NAME=from-env\nPORT=7000\n")
	cfg, err := load(dir, map[string]string{
		"APP_NAME": "from-os",
		"PORT":     "9999",
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.App.Name != "from-os" {
		t.Errorf("Name = %q, want from-os", cfg.App.Name)
	}
	if cfg.HTTP.Port != 9999 {
		t.Errorf("Port = %d, want 9999", cfg.HTTP.Port)
	}
}

func TestHTTPAddr(t *testing.T) {
	h := HTTPConfig{Port: 9090}
	if got := h.Addr(); got != ":9090" {
		t.Errorf("Addr() = %q, want :9090", got)
	}
}

func TestEmptyOverrides(t *testing.T) {
	dir := t.TempDir()
	writeEnvFile(t, dir, ".env", "PORT=7000\nAPP_NAME=local\n")
	cfg, err := load(dir, map[string]string{"PORT": ""})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Port != 8080 || cfg.App.Name != "local" {
		t.Errorf("got port %d and name %q",
			cfg.HTTP.Port, cfg.App.Name)
	}
	_, err = load(dir, map[string]string{"APP_NAME": ""})
	if err == nil || !strings.Contains(err.Error(), "APP_NAME") {
		t.Errorf("expected APP_NAME error, got %v", err)
	}
}

func TestResolveAppEnv(t *testing.T) {
	for _, tc := range []struct {
		input map[string]string
		want  string
	}{
		{nil, EnvDevelopment},
		{map[string]string{"APP_ENV": " "}, EnvDevelopment},
		{
			map[string]string{"APP_ENV": " ProDUCtion "},
			EnvProduction,
		},
	} {
		got, err := resolveAppEnv(tc.input)
		if err != nil || got != tc.want {
			t.Errorf("input %v: got %q, %v, want %q",
				tc.input, got, err, tc.want)
		}
	}

	invalid := map[string]string{"APP_ENV": "staging"}
	if _, err := resolveAppEnv(invalid); err == nil {
		t.Error("expected staging to be rejected")
	}

}

func TestProductionRequiresDatabaseURL(t *testing.T) {
	_, err := load(t.TempDir(), map[string]string{
		"APP_ENV":  EnvProduction,
		"APP_NAME": "tessera",
	})

	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("expected DATABASE_URL error, got %v", err)
	}
}
