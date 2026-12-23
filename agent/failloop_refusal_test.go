package agent

import (
	"testing"
)

// A platform control refusal is not a tool failure: the call never ran. Counting
// it lets three refusals of the same call pause the run as a "failure loop",
// which for an approval-pending target is the opposite of what the platform asks
// the model to do (retry the same call after the approval) and for a rule block
// is the opposite of its own instruction not to reach the target another way.
func TestFailLoopIgnoresPlatformControlRefusals(t *testing.T) {
	refusals := map[string]string{
		"approval pending": platformControlBanner + " TARGET_APPROVAL_PENDING: the connection to a.ctf:443 was not opened: a.ctf is not approved for task 7. An approval was requested. Retry the same call after the approval. Do not fetch the target with another tool or by its address.",
		"rule blocked":     platformControlBanner + " TARGET_RULE_BLOCKED: the connection to a.ctf:443 was not opened: a.ctf is blocked by an asset rule. Do not fetch the target with another tool or by its address.",
		"gate unavailable": platformControlBanner + " TARGET_GATE_UNAVAILABLE: the connection to a.ctf:443 was not opened: the target scope of the session did not reach the connection. Do not fetch the target with another tool or by its address.",
	}
	for name, refusal := range refusals {
		t.Run(name, func(t *testing.T) {
			d := newFailLoopDetector()
			const input = `{"url":"https://a.ctf/"}`
			for i := 0; i < failLoopRepeatThreshold(); i++ {
				d.onToolUse("tool-1", "WebFetch", input)
				if err := d.onToolResult("tool-1", refusal, true); err != nil {
					t.Fatalf("refusal %d of the same call tripped the failure loop: %v", i+1, err)
				}
			}
		})
	}
}

// A real deterministic failure still trips the guard, so the exclusion above
// cannot turn the loop guard off.
func TestFailLoopStillCountsAToolFailure(t *testing.T) {
	d := newFailLoopDetector()
	const input = `{"command":"ls /nonexistent"}`
	var last error
	for i := 0; i < failLoopRepeatThreshold(); i++ {
		d.onToolUse("tool-1", "Bash", input)
		last = d.onToolResult("tool-1", "ls: cannot access '/nonexistent': No such file or directory", true)
	}
	if last == nil {
		t.Fatal("a repeated real tool failure no longer trips the failure loop")
	}
}
