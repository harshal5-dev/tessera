package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDotEnvSyntax(t *testing.T) {
	dir := t.TempDir()
	content := "# comment\n" +
		"export APP_NAME=\"tessera local\"\n" +
		"APP_LOG_LEVEL='warn'\n" +
		"PORT=7001\n"
	writeEnvFile(t, dir, ".env", content)

	envMap := map[string]string{}
	path := filepath.Join(dir, ".env")

	if err := loadDotEnvFile(path, envMap); err != nil {
		t.Fatalf("load dotenv: %v", err)
	}

	want := map[string]string{
		"APP_NAME":      "tessera local",
		"APP_LOG_LEVEL": "warn",
		"PORT":          "7001",
	}
	for key, expected := range want {
		if got := envMap[key]; got != expected {
			t.Errorf("%s = %q, want %q", key, got, expected)
		}
	}
}

func TestMalformedDotEnvLine(t *testing.T) {
	dir := t.TempDir()
	writeEnvFile(t, dir, ".env", "NOT_VALID_LINE\n")
	err := loadDotEnv(dir, EnvDevelopment, map[string]string{})
	if err == nil || !strings.Contains(err.Error(), ".env:1") {
		t.Fatalf("error = %v, want file:line error", err)
	}
}

func TestProductionIgnoresMalformedFile(t *testing.T) {
	dir := t.TempDir()
	writeEnvFile(t, dir, ".env", "NOT_VALID_LINE")
	err := loadDotEnv(dir, EnvProduction, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
}

func writeEnvFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	err := os.WriteFile(path, []byte(content), 0o600)
	if err != nil {
		t.Fatal(err)
	}
}
