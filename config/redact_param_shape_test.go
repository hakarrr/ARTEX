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

// The libpq keyword form has the same root cause: the scanner knew auth,
// password, passwd, pgpassword and sslpassword, so a bare pwd= or pass= in a
// DSN printed its value.
func TestRedactMasksBarePasswordKeywords(t *testing.T) {
	secret := "hunter2swordfish"
	cases := []string{
		"host=db user=u pwd=" + secret,
		"host=db user=u pass=" + secret,
		"host=db user=u PASS=" + secret,
		"host=db user=u Pwd = " + secret,
		"host=db user=u pass='" + secret + "'",
	}
	for _, dsn := range cases {
		if out := Redact(dsn); strings.Contains(out, secret) {
			t.Fatalf("Redact(%q) printed the secret: %q", dsn, out)
		}
	}
	// A keyword that merely contains one of the spellings is not a password.
	plain := "host=db user=u bypass=ok passfile=/run/secret sslmode=require"
	if out := Redact(plain); out != plain {
		t.Fatalf("Redact(%q) changed an ordinary DSN to %q", plain, out)
	}
}

// The replacement keeps the spelling the configuration used. A length switch
// used to choose it, which cannot tell "pass" from "auth": both are four bytes.
func TestRedactKeepsTheKeywordItMasked(t *testing.T) {
	if out := Redact("host=db pass=hunter2swordfish"); !strings.Contains(out, "pass=****") {
		t.Fatalf("Redact masked pass= as something else: %q", out)
	}
	if out := Redact("host=db auth=hunter2swordfish"); !strings.Contains(out, "auth=****") {
		t.Fatalf("Redact masked auth= as something else: %q", out)
	}
}
