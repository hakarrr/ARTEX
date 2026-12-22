package config

import (
	"strings"
	"testing"
)

// A query or fragment parameter that carries a secret has to be masked whatever
// it is called. The check used to be an exact list keyed by the length of the
// name, so it held only the spellings someone had already seen in a log, and
// every other spelling printed its value in the log-safe view.
func TestRedactMasksSecretParametersWhateverTheyAreCalled(t *testing.T) {
	secret := "hunter2swordfish"
	names := []string{
		"pwd", "pass", "db_password", "private_key", "client_key",
		"x-api-key", "x.api.key", "signature", "sig", "credential",
		"credentials", "bearer", "sas", "session", "cookie", "PWD", "Pass",
	}
	for _, name := range names {
		t.Run("query/"+name, func(t *testing.T) {
			dsn := "postgres://user@host:5432/app?" + name + "=" + secret
			out := Redact(dsn)
			if strings.Contains(out, secret) {
				t.Fatalf("Redact(%q) printed the secret: %q", dsn, out)
			}
		})
		t.Run("fragment/"+name, func(t *testing.T) {
			dsn := "postgres://user@host:5432/app#" + name + "=" + secret
			out := Redact(dsn)
			if strings.Contains(out, secret) {
				t.Fatalf("Redact(%q) printed the secret: %q", dsn, out)
			}
		})
	}
}

// The mask has to hold for a name the list never knew, which is the point of
// matching the ending rather than the whole name.
func TestRedactMasksAnUnseenSecretParameterName(t *testing.T) {
	dsn := "postgres://user@host:5432/app?tenant_api_key=hunter2swordfish"
	if out := Redact(dsn); strings.Contains(out, "hunter2swordfish") {
		t.Fatalf("Redact(%q) printed the secret: %q", dsn, out)
	}
}

// Masking a harmless parameter costs a little legibility, so the rule must not
// swallow the parameters a DSN really carries.
func TestRedactKeepsOrdinaryParametersReadable(t *testing.T) {
	dsn := "postgres://user@host:5432/app?application_name=artex&sslmode=require&connect_timeout=5&dbname=app&target_session_attrs=read-write&passfile=/run/secret"
	out := Redact(dsn)
	for _, want := range []string{"application_name=artex", "sslmode=require", "connect_timeout=5", "dbname=app", "target_session_attrs=read-write", "passfile="} {
		if !strings.Contains(out, want) {
			t.Fatalf("Redact masked an ordinary parameter, want %q in %q", want, out)
		}
	}
}

// A name that merely contains one of the endings is not a secret: the rule is
// an ending, not a substring, or every parameter would be masked.
func TestIsDSNSecretParamMatchesEndingsOnly(t *testing.T) {
	secret := []string{"pwd", "pass", "password", "api_key", "x-api-key", "private_key", "signature", "access_token", "client_secret", "sslpassword"}
	for _, name := range secret {
		if !isDSNSecretParam(name) {
			t.Errorf("isDSNSecretParam(%q) = false, want true", name)
		}
	}
	plain := []string{"", "host", "port", "user", "dbname", "sslmode", "options", "application_name", "connect_timeout", "passfile", "keyword", "tokenizer", "monkeybusiness"}
	for _, name := range plain {
		if isDSNSecretParam(name) {
			t.Errorf("isDSNSecretParam(%q) = true, want false", name)
		}
	}
}
