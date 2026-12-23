package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// --max-retries is advertised in the help and its value is validated, but the
// scan opens one connection per target and port and never retries. Accepting the
// flag tells the operator a knob took effect that does not exist.
func TestMaxRetriesIsRefused(t *testing.T) {
	_, err := parseArgs([]string{"--max-retries", "3", "127.0.0.1"}, []int{80})
	if err == nil {
		t.Fatal("--max-retries was accepted; the scan does not retry, so the flag has to be refused")
	}
	if !strings.Contains(err.Error(), "--max-retries") {
		t.Fatalf("error %q does not name the option", err)
	}
	if strings.Contains(supportedHelp, "--max-retries") {
		t.Fatal("the help still advertises --max-retries")
	}
}

// An output file the caller asked for that cannot be written must not read as a
// successful scan: the caller gets exit 0 and no file.
func TestOutputWriteFailureIsNotSuccess(t *testing.T) {
	useServices(t)
	for _, opt := range []string{"-oX", "-oN"} {
		t.Run(opt, func(t *testing.T) {
			tp := newTaskProxy(t, []string{"203.0.113.10/32"}, nil,
				map[string]string{"203.0.113.10:80": listenTarget(t)})
			missing := filepath.Join(t.TempDir(), "no-such-dir", "scan.out")
			code, _, errOut := scanWith(tp.env, "-Pn", "-p", "80", "203.0.113.10", opt, missing)
			if code == 0 {
				t.Fatalf("exit 0 for a scan whose %s output could not be written; stderr=%q", opt, errOut)
			}
			if !strings.Contains(errOut, missing) {
				t.Fatalf("stderr %q does not name the file it could not write", errOut)
			}
		})
	}
}
