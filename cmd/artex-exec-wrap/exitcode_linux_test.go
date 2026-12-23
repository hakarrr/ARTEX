//go:build linux

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A command killed by a signal has no exit code of its own. A shell reports
// 128+signal (137 for SIGKILL, 139 for SIGSEGV, 143 for SIGTERM), and the runner
// and the tool result read that code to tell a killed command from one that
// returned a status of its own.
func TestExitCodeFromSignaledChild(t *testing.T) {
	for _, tc := range []struct {
		sig  syscall.Signal
		want int
	}{
		{syscall.SIGKILL, 137},
		{syscall.SIGTERM, 143},
		{syscall.SIGSEGV, 139},
	} {
		err := exec.Command("sh", "-c", fmt.Sprintf("kill -%d $$", int(tc.sig))).Run()
		if err == nil {
			t.Fatalf("kill -%d: the shell did not die from the signal", int(tc.sig))
		}
		if got := exitCodeFrom(err); got != tc.want {
			t.Errorf("exitCodeFrom(killed by %v) = %d, want %d", tc.sig, got, tc.want)
		}
	}
}

// The ordinary paths keep their codes: a clean exit, a status of the command's
// own, and a command that never started.
func TestExitCodeFromOrdinaryPaths(t *testing.T) {
	if got := exitCodeFrom(nil); got != 0 {
		t.Errorf("exitCodeFrom(nil) = %d, want 0", got)
	}
	if got := exitCodeFrom(exec.Command("sh", "-c", "exit 7").Run()); got != 7 {
		t.Errorf("exitCodeFrom(exit 7) = %d, want 7", got)
	}
	if got := exitCodeFrom(exec.Command("/nonexistent/artex-exec-wrap-test").Run()); got != 1 {
		t.Errorf("exitCodeFrom(start failure) = %d, want 1", got)
	}
}

// The wrapper's own termination reports the shell's code for the signal it
// received: an interrupt is 130, a terminate is 143.
func TestWrapperReportsInterruptAs130(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "--landlock=off", "60000", "--", "sh", "-c", "sleep 30")
	cmd.Dir = "/tmp"
	cmd.Env = append(os.Environ(), testMainEnv+"=1")
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		_ = cmd.Process.Kill()
		t.Fatal(err)
	}
	werr := cmd.Wait()
	var ee *exec.ExitError
	if !errors.As(werr, &ee) {
		t.Fatalf("wrapper wait = %v, want a non-zero exit; out=%q", werr, out.String())
	}
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() && ws.Signal() == syscall.SIGINT {
		return // the wrapper died of the interrupt itself: the shell reports 130 too
	}
	if got := ee.ExitCode(); got != 130 {
		t.Fatalf("wrapper exit = %d, want 130 (128+SIGINT); out=%q", got, out.String())
	}
}
