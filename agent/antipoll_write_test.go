package agent

import (
	"encoding/json"
	"testing"
)

// bashPollInput renders the tool input a Bash call carries.
func bashPollInput(t *testing.T, command string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// A write to the target breaks the poll streak the way a Bash POST does. curl
// and wget accept the body through several flags, and a command that only uses
// one of the ones the guard did not know is counted as a read poll: three
// identical posts with a sleep between them then pause the run as a polling
// loop while it was writing.
func TestBashWritesResetThePollStreak(t *testing.T) {
	for _, command := range []string{
		`curl -s --json '{"a":1}' https://a.ctf/api`,
		`curl -s --json=@body.json https://a.ctf/api`,
		`curl -T /tmp/payload https://a.ctf/upload`,
		`curl --upload-file=/tmp/payload https://a.ctf/upload`,
		`curl --data-urlencode 'a=1' https://a.ctf/form`,
		`curl --data-ascii 'a=1' https://a.ctf/form`,
		`wget -qO- --post-data 'a=1' https://a.ctf/`,
		`wget -qO- --post-file=body.json https://a.ctf/`,
	} {
		call := classifyPollCall("Bash", bashPollInput(t, command))
		if !call.reset {
			t.Errorf("%s: classified as a read poll (sig %q); three of them with a sleep pause the run as a polling loop", command, call.sig)
		}
	}
}

// The read side has to keep counting, or the guard stops working.
func TestBashReadsStayPolls(t *testing.T) {
	for _, command := range []string{
		`curl -s https://a.ctf/job/1`,
		`curl -s -H 'accept: application/json' https://a.ctf/job/1`,
		`wget -qO- https://a.ctf/job/1`,
	} {
		call := classifyPollCall("Bash", bashPollInput(t, command))
		if call.reset || call.sig == "" || !call.requireHash {
			t.Errorf("%s: no longer a read poll (reset=%v sig=%q requireHash=%v)", command, call.reset, call.sig, call.requireHash)
		}
	}
}
