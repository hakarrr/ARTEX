package db

import (
	"encoding/json"
	"testing"
	"time"
)

// The findings page's stat cards count archived findings, so the task filter has
// to offer the tasks those findings belong to even though their rows are gone.
func TestFindingStatsOffersArchivedTaskFilterOptions(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()
	expID, err := d.CreateExploration("findings filter", "archived task options")
	if err != nil {
		t.Fatal(err)
	}
	var taskID int64
	if err := d.QueryRow(`INSERT INTO tasks(name, description, goal, exploration_id)
VALUES ('archived findings filter', 'archived description', 'goal', $1) RETURNING id`, expID).Scan(&taskID); err != nil {
		t.Fatal(err)
	}
	defer func() { cleanupErr(t, "task", d.DeleteTask(taskID)) }()
	defer func() { _, _ = d.Exec(`DELETE FROM explorations WHERE id=$1`, expID) }()
	stats, err := json.Marshal(map[string]any{
		"finding_stats": map[string]any{"total": 3, "critical": 1, "high": 2, "vulnclasses": []string{"rce"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SetPaused(taskID, true); err != nil {
		t.Fatal(err)
	}
	job, err := d.QueueTaskArchive(taskID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`UPDATE task_archives SET task_name='archived findings filter',
task_description='archived description', aggregate_stats=$2 WHERE id=$1`, job.ID, string(stats)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`UPDATE tasks SET archived_at=$2 WHERE id=$1`, taskID, time.Now()); err != nil {
		t.Fatal(err)
	}

	got, err := d.FindingStatsForCompany("")
	if err != nil {
		t.Fatal(err)
	}
	for _, opt := range got.Tasks {
		if opt.ID == taskID {
			if opt.Count != 3 {
				t.Fatalf("archived task filter count = %d, want 3", opt.Count)
			}
			if opt.Name != "archived findings filter" {
				t.Fatalf("archived task filter name = %q", opt.Name)
			}
			return
		}
	}
	t.Fatalf("archived task %d missing from the findings task filter (%d options)", taskID, len(got.Tasks))
}
