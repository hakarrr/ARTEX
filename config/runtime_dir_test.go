package config

import (
	"os"
	"path/filepath"
	"testing"
)

// `go run` puts its binary in a subdirectory of the temp dir, never in the temp
// dir itself, so a binary installed there keeps its own directory: the config
// and data next to it are the ones the operator meant.
func TestGoRunDirExcludesABinaryInstalledInTheTempDir(t *testing.T) {
	tmp := os.TempDir()
	if isGoRunDir(tmp) {
		t.Errorf("isGoRunDir(%q) = true; a binary installed in the temp dir is not a go-run build", tmp)
	}
	if !isGoRunDir(filepath.Join(tmp, "go-build123", "b001", "exe", "artex")) {
		t.Errorf("isGoRunDir did not recognize a go-run build directory under %q", tmp)
	}
}

// A temp dir at the filesystem root contains everything, so it cannot be the
// signal that a binary is throwaway: every path would resolve against the CWD.
func TestGoRunDirIgnoresARootTempDir(t *testing.T) {
	t.Setenv("TMPDIR", string(filepath.Separator))
	if isGoRunDir("/usr/local/bin") {
		t.Error("isGoRunDir treats every directory as a go-run build when the temp dir is the filesystem root")
	}
}

// SkillDir documents that it creates the directory, and its caller aborts
// startup when it cannot: returning the path with no error sends the panel on to
// fail somewhere else, or to start with no skills at all.
func TestSkillDirReportsADirectoryItCouldNotCreate(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A regular file stands where the skill dir's parent has to be, so the
	// directory cannot be created however the process is privileged.
	t.Setenv("ARTEX_SKILL_DIR", filepath.Join(blocker, "skills"))
	if got, err := SkillDir(); err == nil {
		t.Fatalf("SkillDir returned %q with no error for a directory it did not create", got)
	}
}
