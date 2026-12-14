package gitutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runGitTestCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestCollectDiffModesAndUntracked(t *testing.T) {
	dir := t.TempDir()
	runGitTestCmd(t, dir, "init", "-b", "main")
	runGitTestCmd(t, dir, "config", "user.name", "Test")
	runGitTestCmd(t, dir, "config", "user.email", "test@example.com")

	// Fresh repo with no commits yet, staged file only.
	if HasHeadCommit(dir) {
		t.Fatal("expected HasHeadCommit false before first commit")
	}
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTestCmd(t, dir, "add", "a.go")

	files, root, err := CollectDiff(Options{Dir: dir, Mode: ModeWorking, IncludeUntracked: true})
	if err != nil {
		t.Fatalf("CollectDiff fresh repo failed: %v", err)
	}
	if root == "" || len(files) != 1 || files[0].Path() != "a.go" {
		t.Fatalf("expected staged a.go in fresh repo, got %+v", files)
	}

	runGitTestCmd(t, dir, "commit", "-m", "init")
	if !HasHeadCommit(dir) {
		t.Fatal("expected HasHeadCommit true after commit")
	}

	// Add untracked file and respect .gitignore.
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("ignored.go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ignored.go"), []byte("package ignored\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.go"), []byte("package a\nfunc f() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, _, err = CollectDiff(Options{Dir: dir, Mode: ModeWorking, IncludeUntracked: true})
	if err != nil {
		t.Fatalf("CollectDiff with untracked failed: %v", err)
	}
	foundNew := false
	for _, f := range files {
		if f.Path() == "ignored.go" {
			t.Fatal("ignored.go must not be included")
		}
		if f.Path() == "new.go" {
			foundNew = true
		}
	}
	if !foundNew {
		t.Fatalf("expected untracked new.go in files, got %+v", files)
	}

	// Non-git directory returns error.
	if _, err := RepoRoot(t.TempDir()); err == nil {
		t.Fatal("expected error for non-git directory")
	}
}
