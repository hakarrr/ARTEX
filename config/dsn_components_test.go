package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A TLS knob is not a database. Setting only ARTEX_PG_SSLMODE must not replace
// the connection the config file describes with a localhost one nobody asked
// for.
func TestSSLModeAloneDoesNotShadowTheConfigFile(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"database":{"dsn":"postgres://filedb/artex"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARTEX_CONFIG", cfgPath)
	clearPGComponentEnv(t)
	t.Setenv("ARTEX_PG_DSN", "")
	t.Setenv("ARTEX_PG_SSLMODE", "require")

	got, source, err := PostgresDSN()
	if err != nil {
		t.Fatal(err)
	}
	if got != "postgres://filedb/artex" {
		t.Fatalf("PostgresDSN() = %q (from %s); a lone ARTEX_PG_SSLMODE replaced the configured database", got, source)
	}
}

// A port is not a database either: on its own it cannot say what to connect to,
// so it must not build a connection and must not hide the config file.
func TestPortAloneDoesNotBuildAConnection(t *testing.T) {
	t.Setenv("ARTEX_CONFIG", filepath.Join(t.TempDir(), "nope.json"))
	clearPGComponentEnv(t)
	t.Setenv("ARTEX_PG_DSN", "")
	t.Setenv("ARTEX_PG_PORT", "6543")

	got, _, err := PostgresDSN()
	if err == nil {
		t.Fatalf("PostgresDSN() = %q with no error; a lone ARTEX_PG_PORT built a connection nobody configured", got)
	}
	if !strings.Contains(err.Error(), "ARTEX_PG_PORT") {
		t.Fatalf("error %q does not name the component that was set", err)
	}
}

// A password cannot be placed in the URL without a user, so it must be reported
// rather than dropped: the panel would connect without the credential the
// operator set, as whatever role the server picks.
func TestPasswordWithoutUserIsReported(t *testing.T) {
	t.Setenv("ARTEX_CONFIG", filepath.Join(t.TempDir(), "nope.json"))
	clearPGComponentEnv(t)
	t.Setenv("ARTEX_PG_DSN", "")
	t.Setenv("ARTEX_PG_HOST", "postgres")
	t.Setenv("ARTEX_PG_PASSWORD", "s3cret")

	got, _, err := PostgresDSN()
	if err == nil {
		t.Fatalf("PostgresDSN() = %q with no error; the password was dropped from the connection", got)
	}
	if !strings.Contains(err.Error(), "ARTEX_PG_USER") {
		t.Fatalf("error %q does not name the missing user", err)
	}
}
