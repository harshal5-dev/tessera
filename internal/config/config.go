package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/caarlos0/env/v11"
)

func Load() (Config, error) {
	return load(".", env.ToMap(os.Environ()))
}

func load(dir string, envMap map[string]string) (Config, error) {
	if envMap == nil {
		envMap = make(map[string]string)
	}

	appEnv, err := resolveAppEnv(envMap)
	if err != nil {
		return Config{}, err
	}

	if err := loadDotEnv(dir, appEnv, envMap); err != nil {
		return Config{}, err
	}

	if appEnv == EnvDevelopment {
		if _, exists := envMap["DATABASE_URL"]; !exists {
			envMap["DATABASE_URL"] = localDatabaseURL
		}
	}

	var cfg Config
	opts := env.Options{Environment: envMap}
	if err := env.ParseWithOptions(&cfg, opts); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}

	cfg.App.Env = strings.ToLower(strings.TrimSpace(cfg.App.Env))
	cfg.App.Name = strings.TrimSpace(cfg.App.Name)
	cfg.App.LogLevel = strings.ToLower(strings.TrimSpace(cfg.App.LogLevel))

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func resolveAppEnv(envMap map[string]string) (string, error) {
	envName := EnvDevelopment

	if raw, ok := envMap["APP_ENV"]; ok {
		envName = strings.ToLower(strings.TrimSpace(raw))
	}
	if envName == "" {
		envName = EnvDevelopment
	}

	switch envName {
	case EnvDevelopment, EnvProduction:
		return envName, nil
	default:
		return "", fmt.Errorf(
			"config: APP_ENV must be %s or %s, got %q",
			EnvDevelopment, EnvProduction, envName,
		)
	}
}
