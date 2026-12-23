package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --max-retries is accepted so a script that passes it keeps working, but the
// scan opens one connection per target and port and never retries, so the flag
// has to say it had no effect instead of leaving the caller to assume it did.
func TestMaxRetriesWarnsAndLeavesTheScanAlone(t *testing.T) {
	useServices(t)
	tp := newTaskProxy(t, []string{"203.0.113.10/32"}, nil,
		map[string]string{"203.0.113.10:80": listenTarget(t)})
	dir := t.TempDir()
	withFlag := filepath.Join(dir, "with.xml")
	without := filepath.Join(dir, "without.xml")

	code, outWith, errWith := scanWith(tp.env, "-Pn", "-p", "80", "203.0.113.10", "--max-retries", "5", "-oX", withFlag)
	if code != 0 {
		t.Fatalf("--max-retries broke a scan that used to work: exit %d\nstderr:\n%s", code, errWith)
	}
	if !strings.Contains(errWith, "--max-retries") || !strings.Contains(errWith, "no effect") {
		t.Fatalf("no warning that --max-retries has no effect; stderr=%q", errWith)
	}
	code, outWithout, errWithout := scanWith(tp.env, "-Pn", "-p", "80", "203.0.113.10", "-oX", without)
	if code != 0 {
		t.Fatalf("control scan: exit %d\nstderr:\n%s", code, errWithout)
	}
	if strings.Contains(errWithout, "--max-retries") {
		t.Fatalf("the warning appears without the flag; stderr=%q", errWithout)
	}
	if outWith != outWithout {
		t.Fatalf("--max-retries changed the scan output:\nwith:\n%s\nwithout:\n%s", outWith, outWithout)
	}
	withXML, err := os.ReadFile(withFlag)
	if err != nil {
		t.Fatalf("scan with --max-retries wrote no XML: %v", err)
	}
	withoutXML, err := os.ReadFile(without)
	if err != nil {
		t.Fatalf("control scan wrote no XML: %v", err)
	}
	if !strings.Contains(string(withXML), `state="open"`) {
		t.Fatalf("scan with --max-retries did not report the open port:\n%s", withXML)
	}
	if !strings.Contains(string(withoutXML), `state="open"`) {
		t.Fatalf("control scan did not report the open port:\n%s", withoutXML)
	}
	if strings.Contains(supportedHelp, "--max-retries") {
		t.Fatal("the help still advertises --max-retries")
	}
}

// The value is still consumed, so a script passing it does not have its target
// read as the option's value.
func TestMaxRetriesConsumesItsValue(t *testing.T) {
	o, err := parseArgs([]string{"--max-retries", "3", "127.0.0.1"}, []int{80})
	if err != nil {
		t.Fatalf("--max-retries was refused: %v", err)
	}
	if len(o.targets) != 1 || o.targets[0] != "127.0.0.1" {
		t.Fatalf("targets %v, want [127.0.0.1]", o.targets)
	}
	if _, err := parseArgs([]string{"--max-retries", "soon", "127.0.0.1"}, []int{80}); err == nil {
		t.Fatal("a non-numeric --max-retries was accepted")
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
