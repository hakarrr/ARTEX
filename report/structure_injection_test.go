package report

import (
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
)

// Text that reaches the report from a finding or a task is data. A line that is
// a setext underline or a thematic break restructures the document around it:
// "Intro\n===" turns the line above into a level-one heading, and a newline in a
// one-line field breaks the list item and lets the rest of the text start its own
// block.
func TestReportTextCannotRestructureTheDocument(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		finding *db.DBFinding
		forbid  []string
	}{
		{
			name: "setext underline in a summary",
			finding: &db.DBFinding{
				ID: 1, Name: "Reflected XSS", Severity: "high", Summary: "Payload reflected\n===\nrest of the page",
			},
			forbid: []string{"\n===", "\n---\nrest"},
		},
		{
			name: "thematic break in a summary",
			finding: &db.DBFinding{
				ID: 2, Name: "Open redirect", Severity: "medium", Summary: "see below\n***\nnot part of it",
			},
			forbid: []string{"\n***"},
		},
		{
			name: "underline as the whole summary",
			finding: &db.DBFinding{
				ID: 4, Name: "Header injection", Severity: "low", Summary: "***",
			},
			forbid: []string{"\n***"},
		},
		{
			name: "newline inside the class field",
			finding: &db.DBFinding{
				ID: 5, Name: "Verbose error", Severity: "info", VulnClass: "info_disclosure\n## Injected",
			},
			forbid: []string{"\n## Injected"},
		},
		{
			name: "heading inside a task description",
			finding: &db.DBFinding{
				ID: 3, Name: "Weak TLS", Severity: "low", TaskDescription: "audit target\n## Injected heading",
			},
			forbid: []string{"\n## Injected"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, out := range []string{
				FindingsMarkdown([]*db.DBFinding{c.finding}, now),
				SingleFindingMarkdown(c.finding, now),
			} {
				for _, bad := range c.forbid {
					if strings.Contains(out, bad) {
						t.Fatalf("report carries %q, which restructures the document:\n%s", bad, out)
					}
				}
			}
		})
	}
}
