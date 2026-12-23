package agent

import (
	"testing"

	"github.com/Autumn-27/artex/db"
)

// A target that is not in the asset graph yet has no id to bind, so the summary
// is the only target signal the planner can give. Two directions that name
// different hosts are different work even though the fingerprint collapses their
// digits, and refusing one sends its work to the other host's worker.
func TestFindDuplicateIntentKeepsDifferentTargetsApart(t *testing.T) {
	existing := []*db.Node{testIntentNode(126, "running", "Probe 10.0.0.5 for the login form", nil)}

	for _, summary := range []string{
		"Probe 10.0.0.6 for the login form",
		"Probe 10.0.0.5:8443 for the login form",
		"Probe 10.0.0.5 peer 2 for the login form",
		"Probe 10.0.0.5 for the login form 2",
	} {
		if dup := findDuplicateIntent(summary, nil, nil, existing, nil); dup != nil {
			t.Errorf("%q refused as a duplicate of #%d: the two directions name different targets", summary, dup.ID)
		}
	}

	// The same target in the same words is still a duplicate.
	if dup := findDuplicateIntent("Probe 10.0.0.5 for the login form", nil, nil, existing, nil); dup == nil || dup.ID != 126 {
		t.Errorf("identical direction not refused as a duplicate, got %+v", dup)
	}

	// A shared asset still decides, whatever the summaries say.
	bound := []*db.Node{testIntentNode(127, "running", "Probe 10.0.0.5 for the login form", []int64{9})}
	if dup := findDuplicateIntent("Probe 10.0.0.6 for the login form", []int64{9}, nil, bound, nil); dup == nil || dup.ID != 127 {
		t.Errorf("a shared asset no longer counts as a duplicate, got %+v", dup)
	}
}
