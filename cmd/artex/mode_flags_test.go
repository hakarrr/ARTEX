package main

import (
	"context"
	"flag"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A flag that only modifies a standalone mode must be refused when that mode is
// absent. Ignored, it falls through to a full server start, so an operator who
// left out -rotate-secrets gets a backend instead of a rotation and the
// egress-guard script gets a backend instead of the allowlist it asked for.
func TestModeOnlyFlagsAreRefusedWithoutTheirMode(t *testing.T) {
	if os.Getenv("ARTEX_TEST_MODE_FLAG") == "1" {
		flag.CommandLine = flag.NewFlagSet("artex", flag.ContinueOnError)
		os.Args = append([]string{"artex"}, strings.Split(os.Getenv("ARTEX_TEST_MODE_ARGS"), "\x1f")...)
		os.Exit(run())
	}
	for _, tc := range []struct {
		name string
		flag string
		args string
		mode string
	}{
		{"rotate_old_without_rotate_secrets", "-rotate-old-secret-file", "-rotate-old-secret-file=/tmp/old.key", "-rotate-secrets"},
		{"rotate_new_without_rotate_secrets", "-rotate-new-secret-file", "-rotate-new-secret-file=/tmp/new.key", "-rotate-secrets"},
		{"export_tasks_without_export_scope", "-export-egress-guard-tasks", "-export-egress-guard-tasks=7", "-export-egress-guard-scope"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestModeOnlyFlagsAreRefusedWithoutTheirMode$")
			cmd.Env = append(os.Environ(), "ARTEX_TEST_MODE_FLAG=1", "ARTEX_TEST_MODE_ARGS="+tc.args)
			output, err := cmd.CombinedOutput()
			out := string(output)
			if ctx.Err() != nil {
				t.Fatalf("%s: the flag was accepted and run() went on to start the server: %q", tc.name, out)
			}
			if strings.Contains(out, "listening on") || strings.Contains(out, "penetration testing system") {
				t.Fatalf("%s: %s without %s started the server anyway: %q", tc.name, tc.flag, tc.mode, out)
			}
			if err == nil {
				t.Fatalf("%s: exit 0 for %s without %s: %q", tc.name, tc.flag, tc.mode, out)
			}
			if !strings.Contains(out, tc.flag) || !strings.Contains(out, tc.mode) {
				t.Fatalf("%s: the error does not name both %s and %s: %q", tc.name, tc.flag, tc.mode, out)
			}
		})
	}
}
