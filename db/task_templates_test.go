package db

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTaskTemplateCRUDAndNormalizedUniqueness(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	// Registered FIRST so it runs LAST, after the row cleanup below.
	t.Cleanup(func() { d.Close() })

	suffix := time.Now().UnixNano()
	name := fmt.Sprintf("Template %d", suffix)
	created, err := d.CreateTaskTemplate(TaskTemplateInput{
		Name:        "  " + strings.ReplaceAll(name, " ", "   ") + "  ",
		Description: "  initial description  ",
		Goal:        "  initial goal  ",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := d.DeleteTaskTemplate(created.ID)
		cleanupErr(t, "template", err)
	})
	if created.Name != name || created.Description != "initial description" || created.Goal != "initial goal" {
		t.Fatalf("template was not normalized: %+v", created)
	}

	if _, err := d.CreateTaskTemplate(TaskTemplateInput{
		Name: strings.ToUpper(name), Description: "duplicate", Goal: "duplicate",
	}); !errors.Is(err, ErrTaskTemplateNameConflict) {
		t.Fatalf("duplicate create error = %v, want %v", err, ErrTaskTemplateNameConflict)
	}

	got, err := d.GetTaskTemplate(created.ID)
	if err != nil || got == nil || got.Name != name {
		t.Fatalf("GetTaskTemplate = %+v, %v", got, err)
	}
	listed, err := d.ListTaskTemplates()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, template := range listed {
		if template.ID == created.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("created template %d missing from list", created.ID)
	}

	updatedName := name + " updated"
	updated, err := d.UpdateTaskTemplate(created.ID, TaskTemplateInput{
		Name: updatedName, Description: "new description", Goal: "new goal",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != updatedName || updated.Description != "new description" || updated.Goal != "new goal" {
		t.Fatalf("unexpected updated template: %+v", updated)
	}

	if _, err := d.CreateTaskTemplate(TaskTemplateInput{Name: "", Description: "x", Goal: "y"}); !errors.Is(err, ErrTaskTemplateInvalid) {
		t.Fatalf("empty name error = %v, want %v", err, ErrTaskTemplateInvalid)
	}
	deleted, err := d.DeleteTaskTemplate(created.ID)
	if err != nil || !deleted {
		t.Fatalf("DeleteTaskTemplate = %v, %v", deleted, err)
	}
	deleted, err = d.DeleteTaskTemplate(created.ID)
	if err != nil || deleted {
		t.Fatalf("second DeleteTaskTemplate = %v, %v", deleted, err)
	}
}

func TestTaskTemplateDisjointPatchesCompose(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	// Registered FIRST so it runs LAST, after the row cleanup below.
	t.Cleanup(func() { d.Close() })

	created, err := d.CreateTaskTemplate(TaskTemplateInput{
		Name:        fmt.Sprintf("Concurrent template %d", time.Now().UnixNano()),
		Description: "initial description",
		Goal:        "initial goal",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := d.DeleteTaskTemplate(created.ID)
		cleanupErr(t, "template", err)
	})

	description := "description from concurrent patch"
	goal := "goal from concurrent patch"
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, patch := range []TaskTemplatePatch{{Description: &description}, {Goal: &goal}} {
		patch := patch
		wg.Go(func() {
			<-start
			_, err := d.PatchTaskTemplate(created.ID, patch)
			errs <- err
		})
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	got, err := d.GetTaskTemplate(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Description != description || got.Goal != goal {
		t.Fatalf("disjoint patches lost an update: %+v", got)
	}
}

// A category that is gone (deleted while the form was open) or was never there is
// the caller's mistake: the db layer names it, so the handler can answer 400
// instead of passing a raw foreign-key violation through as a 500.
func TestTaskTemplateRejectsAMissingCategory(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { d.Close() })

	suffix := time.Now().UnixNano()
	missing := int64(9000000000) + suffix%1000
	if _, err := d.CreateTaskTemplate(TaskTemplateInput{
		Name:        fmt.Sprintf("Missing category %d", suffix),
		Description: "description",
		Goal:        "goal",
		CategoryID:  &missing,
	}); !errors.Is(err, ErrTaskTemplateCategoryNotFound) {
		t.Fatalf("create with a missing category = %v, want %v", err, ErrTaskTemplateCategoryNotFound)
	}

	created, err := d.CreateTaskTemplate(TaskTemplateInput{
		Name:        fmt.Sprintf("No category %d", suffix),
		Description: "description",
		Goal:        "goal",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := d.DeleteTaskTemplate(created.ID)
		cleanupErr(t, "template", err)
	})
	if _, err := d.PatchTaskTemplate(created.ID, TaskTemplatePatch{SetCategoryID: true, CategoryID: &missing}); !errors.Is(err, ErrTaskTemplateCategoryNotFound) {
		t.Fatalf("patch with a missing category = %v, want %v", err, ErrTaskTemplateCategoryNotFound)
	}
	// The refused patch changed nothing: the template is still uncategorized.
	got, err := d.GetTaskTemplate(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CategoryID != nil {
		t.Fatalf("a refused patch stored category_id = %v", *got.CategoryID)
	}
}

// Only the category's own foreign key is the caller's mistake. A different
// constraint on the same table, or a different code on the same constraint, keeps
// its raw error: turning every 23503 into "category not found" would hide a real
// server fault behind a 400.
func TestTaskTemplateCategoryViolationDetection(t *testing.T) {
	category := &pgconn.PgError{Code: "23503", ConstraintName: "task_templates_category_id_fkey"}
	if !taskTemplateCategoryViolation(fmt.Errorf("insert: %w", category)) {
		t.Fatal("a wrapped category foreign-key violation was not detected")
	}
	if taskTemplateCategoryViolation(&pgconn.PgError{Code: "23503", ConstraintName: "task_templates_other_fkey"}) {
		t.Fatal("another foreign key on the table was read as the category")
	}
	if taskTemplateCategoryViolation(&pgconn.PgError{Code: "23505", ConstraintName: "task_templates_category_id_fkey"}) {
		t.Fatal("a unique violation on the category constraint was read as a missing row")
	}
	if taskTemplateCategoryViolation(errors.New("connection refused")) {
		t.Fatal("an ordinary error was read as a category violation")
	}
}
