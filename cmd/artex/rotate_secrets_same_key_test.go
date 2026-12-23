package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A rotation whose new key is the key already in use re-encrypts every stored
// secret under the same key and still increments auth.password_version, so it
// logs every operator out and reports a completed rotation that rotated
// nothing. It has to be refused before the database is opened.
func TestRotateSecretsRefusesTheKeyAlreadyInUse(t *testing.T) {
	// No database: the refusal must happen before anything connects.
	t.Setenv("ARTEX_CONFIG", filepath.Join(t.TempDir(), "absent-config.json"))
	for _, k := range []string{"ARTEX_PG_DSN", "ARTEX_PG_HOST", "ARTEX_PG_PORT", "ARTEX_PG_USER", "ARTEX_PG_PASSWORD", "ARTEX_PG_DBNAME", "ARTEX_PG_SSLMODE"} {
		t.Setenv(k, "")
	}
	const (
		currentKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n"
		nextKey    = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=\n"
	)
	dir := t.TempDir()
	write := func(name, key string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(key), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	code := runRotateSecrets(write("current.key", currentKey), write("same.key", currentKey))
	// A rotation to a different key is not refused: with no database configured it
	// goes on and fails at the connection instead.
	different := runRotateSecrets(write("current2.key", currentKey), write("next.key", nextKey))
	slog.SetDefault(previous)

	if code != 2 {
		t.Fatalf("rotating to the key already in use exited %d, want a usage error (2); log: %s", code, logged.String())
	}
	if !strings.Contains(logged.String(), "the key already in use") {
		t.Fatalf("the refusal does not say why: %s", logged.String())
	}
	if different == 2 {
		t.Fatalf("a rotation to a different key was refused as a usage error; log: %s", logged.String())
	}
}
