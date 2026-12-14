package gitutil

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Pluto-lxf/diffshield/internal/diffparse"
)

// DiffMode selects which git diff to inspect.
type DiffMode string

const (
	ModeWorking  DiffMode = "working"  // Staged + unstaged changes against HEAD (or index if no commits yet)
	ModeStaged   DiffMode = "staged"   // Staged changes only (`git diff --cached`)
	ModeUnstaged DiffMode = "unstaged" // Unstaged working-tree changes only (`git diff`)
	ModeRange    DiffMode = "range"    // Explicit commit/branch range (`git diff <range>`)
)

// Options controls git diff extraction.
type Options struct {
	Dir              string
	Mode             DiffMode
	Base             string // Base ref for PR checks (uses merge-base `base...HEAD`)
	Range            string // Explicit git diff range like `main..HEAD` or `HEAD~1..HEAD`
	IncludeUntracked bool   // Include untracked non-ignored files in ModeWorking / ModeUnstaged
}

// RepoRoot returns the top-level git repository directory containing dir.
func RepoRoot(dir string) (string, error) {
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return "", err
		}
	}
	out, err := runGit(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("not a git repository (or git unavailable): %w", err)
	}
	return strings.TrimSpace(out), nil
}

// HasHeadCommit reports whether the repository has at least one commit.
func HasHeadCommit(repoRoot string) bool {
	_, err := runGit(repoRoot, "rev-parse", "--verify", "HEAD")
	return err == nil
}

// CollectDiff runs git diff according to opts and returns parsed FileDiffs.
func CollectDiff(opts Options) ([]diffparse.FileDiff, string, error) {
	root, err := RepoRoot(opts.Dir)
	if err != nil {
		return nil, "", err
	}

	args := []string{"diff", "--no-color", "--no-ext-diff", "--unified=3"}
	switch {
	case opts.Range != "":
		args = append(args, opts.Range)
	case opts.Base != "":
		// Verify base ref exists before diffing so invalid refs never silently produce empty diffs.
		if _, err := runGit(root, "rev-parse", "--verify", opts.Base); err != nil {
			return nil, root, fmt.Errorf("base ref %q not found: %w", opts.Base, err)
		}
		args = append(args, opts.Base+"...HEAD")
	case opts.Mode == ModeStaged:
		args = append(args, "--cached")
	case opts.Mode == ModeUnstaged:
		// plain `git diff`
	default: // ModeWorking
		if HasHeadCommit(root) {
			args = append(args, "HEAD")
		} else {
			// Fresh repo with no commits yet: inspect staged index.
			args = append(args, "--cached")
		}
	}

	raw, err := runGit(root, args...)
	if err != nil {
		return nil, root, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}

	files, err := diffparse.ParseString(raw)
	if err != nil {
		return nil, root, err
	}

	// In working/unstaged modes, also inspect newly created untracked files so AI agents
	// cannot smuggle violations in new files prior to `git add`.
	includeUntracked := opts.IncludeUntracked && opts.Range == "" && opts.Base == "" &&
		(opts.Mode == "" || opts.Mode == ModeWorking || opts.Mode == ModeUnstaged)
	if includeUntracked {
		seen := make(map[string]bool, len(files))
		for _, f := range files {
			seen[f.Path()] = true
		}
		untracked, err := listUntrackedFiles(root)
		if err != nil {
			return nil, root, err
		}
		for _, rel := range untracked {
			if seen[rel] {
				continue
			}
			full := filepath.Join(root, filepath.FromSlash(rel))
			info, statErr := os.Stat(full)
			if statErr != nil || info.IsDir() {
				continue
			}
			// Guard against giant binary/data blobs (>10 MB).
			if info.Size() > 10*1024*1024 {
				continue
			}
			content, readErr := os.ReadFile(full)
			if readErr != nil {
				return nil, root, fmt.Errorf("read untracked file %s: %w", rel, readErr)
			}
			files = append(files, diffparse.FromNewFile(rel, content))
		}
	}

	return files, root, nil
}

func listUntrackedFiles(repoRoot string) ([]string, error) {
	out, err := runGit(repoRoot, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, fmt.Errorf("git ls-files untracked: %w", err)
	}
	if out == "" {
		return nil, nil
	}
	parts := strings.Split(out, "\x00")
	var res []string
	for _, p := range parts {
		if p != "" {
			res = append(res, filepath.ToSlash(p))
		}
	}
	return res, nil
}

func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return stdout.String(), nil
}
