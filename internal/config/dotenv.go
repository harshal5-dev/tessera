package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func loadDotEnv(dir, appEnv string, envMap map[string]string) error {
	if appEnv != EnvDevelopment {
		return nil
	}
	return loadDotEnvFile(filepath.Join(dir, ".env"), envMap)
}

func loadDotEnvFile(path string, envMap map[string]string) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("config: open %s: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	lineNo := 0

	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		line = strings.TrimPrefix(line, "export ")
		key, raw, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("config: %s:%d: expected KEY=VALUE", path, lineNo)
		}

		key = strings.TrimSpace(key)
		if key == "" {
			return fmt.Errorf("config: %s:%d: empty key", path, lineNo)
		}

		value := parseDotEnvValue(strings.TrimSpace(raw))

		if _, exists := envMap[key]; exists {
			continue
		}
		envMap[key] = value
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("config: read %s: %w", path, err)
	}
	return nil
}

func parseDotEnvValue(raw string) string {
	size := len(raw)

	if size >= 2 {
		if (raw[0] == '"' && raw[size-1] == '"') || (raw[0] == '\'' && raw[size-1] == '\'') {
			return raw[1 : size-1]
		}
	}
	return raw
}
