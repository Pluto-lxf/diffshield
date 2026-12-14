package diffparse

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// LineKind indicates whether a diff line was added, deleted, or unchanged context.
type LineKind int

const (
	LineContext LineKind = iota
	LineAdded
	LineDeleted
)

// Line represents a single line within a diff hunk.
type Line struct {
	Kind    LineKind
	OldLine int // 0 for added lines
	NewLine int // 0 for deleted lines
	Content string
}

// Hunk represents one contiguous unified-diff hunk.
type Hunk struct {
	OldStart int
	OldCount int
	NewStart int
	NewCount int
	Header   string
	Lines    []Line
}

// FileDiff represents all changes to a single file in a unified diff.
type FileDiff struct {
	OldPath   string
	NewPath   string
	IsNew     bool
	IsDeleted bool
	IsRenamed bool
	IsBinary  bool
	Hunks     []Hunk
}

// Path returns the effective path (NewPath unless the file was deleted).
func (f FileDiff) Path() string {
	if f.NewPath != "" && f.NewPath != "/dev/null" {
		return f.NewPath
	}
	return f.OldPath
}

// AddedLineNumbers returns a set of 1-based line numbers added in this file.
func (f FileDiff) AddedLineNumbers() map[int]bool {
	m := make(map[int]bool)
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if l.Kind == LineAdded && l.NewLine > 0 {
				m[l.NewLine] = true
			}
		}
	}
	return m
}

// Parse reads a unified git diff from r and returns structured file diffs.
// It streams line-by-line and supports arbitrarily large lines and diffs.
func Parse(r io.Reader) ([]FileDiff, error) {
	reader := bufio.NewReaderSize(r, 64*1024)
	var files []FileDiff
	var curFile *FileDiff
	var curHunk *Hunk
	oldLine := 0
	newLine := 0
	inHunk := false

	flushHunk := func() {
		if curFile != nil && curHunk != nil {
			curFile.Hunks = append(curFile.Hunks, *curHunk)
			curHunk = nil
		}
		inHunk = false
	}

	flushFile := func() {
		flushHunk()
		if curFile != nil {
			files = append(files, *curFile)
			curFile = nil
		}
	}

	for {
		raw, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return nil, fmt.Errorf("read diff: %w", err)
		}
		if raw == "" && err == io.EOF {
			break
		}
		line := strings.TrimRight(raw, "\r\n")

		if strings.HasPrefix(line, "diff --git ") {
			flushFile()
			oldP, newP := parseDiffGitHeader(line)
			curFile = &FileDiff{
				OldPath: oldP,
				NewPath: newP,
			}
			if err == io.EOF {
				break
			}
			continue
		}

		// Handle raw unified diffs without a `diff --git` header (e.g., `diff -u`).
		if curFile == nil && strings.HasPrefix(line, "--- ") {
			curFile = &FileDiff{}
		}

		if curFile == nil {
			if err == io.EOF {
				break
			}
			continue
		}

		if !inHunk {
			switch {
			case strings.HasPrefix(line, "new file mode "):
				curFile.IsNew = true
			case strings.HasPrefix(line, "deleted file mode "):
				curFile.IsDeleted = true
			case strings.HasPrefix(line, "rename from "):
				curFile.IsRenamed = true
				curFile.OldPath = unquoteGitPath(strings.TrimPrefix(line, "rename from "))
			case strings.HasPrefix(line, "rename to "):
				curFile.IsRenamed = true
				curFile.NewPath = unquoteGitPath(strings.TrimPrefix(line, "rename to "))
			case strings.HasPrefix(line, "Binary files ") || line == "GIT binary patch":
				curFile.IsBinary = true
			case strings.HasPrefix(line, "--- "):
				p := parseHeaderPath(strings.TrimPrefix(line, "--- "))
				if p == "/dev/null" {
					curFile.IsNew = true
					curFile.OldPath = "/dev/null"
				} else {
					curFile.OldPath = p
				}
			case strings.HasPrefix(line, "+++ "):
				p := parseHeaderPath(strings.TrimPrefix(line, "+++ "))
				if p == "/dev/null" {
					curFile.IsDeleted = true
					curFile.NewPath = "/dev/null"
				} else {
					curFile.NewPath = p
				}
			case strings.HasPrefix(line, "@@ "):
				h, parseErr := parseHunkHeader(line)
				if parseErr != nil {
					return nil, fmt.Errorf("parse hunk header in %s: %w", curFile.Path(), parseErr)
				}
				curHunk = &h
				oldLine = h.OldStart
				newLine = h.NewStart
				inHunk = true
			}
		} else {
			// Inside a hunk: detect start of next hunk or next non-git file header.
			if strings.HasPrefix(line, "@@ ") {
				flushHunk()
				h, parseErr := parseHunkHeader(line)
				if parseErr != nil {
					return nil, fmt.Errorf("parse hunk header in %s: %w", curFile.Path(), parseErr)
				}
				curHunk = &h
				oldLine = h.OldStart
				newLine = h.NewStart
				inHunk = true
			} else if strings.HasPrefix(line, "\\ No newline at end of file") {
				// Metadata marker; does not increment line counters.
			} else if len(line) == 0 {
				// Empty line inside hunk treated as empty context line.
				curHunk.Lines = append(curHunk.Lines, Line{
					Kind:    LineContext,
					OldLine: oldLine,
					NewLine: newLine,
					Content: "",
				})
				oldLine++
				newLine++
			} else {
				switch line[0] {
				case '+':
					curHunk.Lines = append(curHunk.Lines, Line{
						Kind:    LineAdded,
						NewLine: newLine,
						Content: line[1:],
					})
					newLine++
				case '-':
					curHunk.Lines = append(curHunk.Lines, Line{
						Kind:    LineDeleted,
						OldLine: oldLine,
						Content: line[1:],
					})
					oldLine++
				case ' ':
					curHunk.Lines = append(curHunk.Lines, Line{
						Kind:    LineContext,
						OldLine: oldLine,
						NewLine: newLine,
						Content: line[1:],
					})
					oldLine++
					newLine++
				default:
					// Unexpected line outside diff prefix terminates hunk cleanly.
					flushHunk()
					if strings.HasPrefix(line, "--- ") {
						flushFile()
						curFile = &FileDiff{}
						p := parseHeaderPath(strings.TrimPrefix(line, "--- "))
						if p == "/dev/null" {
							curFile.IsNew = true
							curFile.OldPath = "/dev/null"
						} else {
							curFile.OldPath = p
						}
					}
				}
			}
		}

		if err == io.EOF {
			break
		}
	}

	flushFile()
	return files, nil
}

// ParseString is a convenience wrapper around Parse.
func ParseString(s string) ([]FileDiff, error) {
	return Parse(strings.NewReader(s))
}

// FromNewFile builds a synthetic FileDiff where every line of content is treated as newly added.
// Used for untracked files in working-tree scans.
func FromNewFile(relPath string, content []byte) FileDiff {
	fd := FileDiff{
		OldPath: "/dev/null",
		NewPath: relPath,
		IsNew:   true,
	}
	if isBinaryBytes(content) {
		fd.IsBinary = true
		return fd
	}
	if len(content) == 0 {
		return fd
	}
	rawLines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
		rawLines = rawLines[:len(rawLines)-1]
	}
	if len(rawLines) == 0 {
		return fd
	}
	h := Hunk{
		OldStart: 0,
		OldCount: 0,
		NewStart: 1,
		NewCount: len(rawLines),
		Lines:    make([]Line, 0, len(rawLines)),
	}
	for i, text := range rawLines {
		h.Lines = append(h.Lines, Line{
			Kind:    LineAdded,
			NewLine: i + 1,
			Content: text,
		})
	}
	fd.Hunks = []Hunk{h}
	return fd
}

func isBinaryBytes(b []byte) bool {
	limit := len(b)
	if limit > 8000 {
		limit = 8000
	}
	for i := 0; i < limit; i++ {
		if b[i] == 0 {
			return true
		}
	}
	return false
}

func parseDiffGitHeader(line string) (string, string) {
	rest := strings.TrimPrefix(line, "diff --git ")
	// Handle quoted paths like: diff --git "a/foo bar.go" "b/foo bar.go"
	if strings.HasPrefix(rest, "\"") {
		a, rem, ok := splitQuotedToken(rest)
		if ok {
			b, _, ok2 := splitQuotedToken(strings.TrimSpace(rem))
			if ok2 {
				return stripDiffPrefix(a, "a/"), stripDiffPrefix(b, "b/")
			}
		}
	}
	// Standard unquoted: `a/<path> b/<path>` (paths may contain spaces, so look for ` b/`).
	idx := strings.LastIndex(rest, " b/")
	if idx > 0 {
		a := rest[:idx]
		b := rest[idx+1:]
		return stripDiffPrefix(a, "a/"), stripDiffPrefix(b, "b/")
	}
	parts := strings.Fields(rest)
	if len(parts) >= 2 {
		return stripDiffPrefix(parts[0], "a/"), stripDiffPrefix(parts[1], "b/")
	}
	return "", ""
}

func splitQuotedToken(s string) (string, string, bool) {
	if !strings.HasPrefix(s, "\"") {
		return "", s, false
	}
	escaped := false
	for i := 1; i < len(s); i++ {
		if escaped {
			escaped = false
			continue
		}
		if s[i] == '\\' {
			escaped = true
			continue
		}
		if s[i] == '"' {
			raw := s[:i+1]
			unq, err := strconv.Unquote(raw)
			if err != nil {
				unq = s[1:i]
			}
			return unq, s[i+1:], true
		}
	}
	return "", s, false
}

func parseHeaderPath(raw string) string {
	// Strip optional tab timestamp produced by `diff -u`.
	if tab := strings.IndexByte(raw, '\t'); tab >= 0 {
		raw = raw[:tab]
	}
	raw = strings.TrimSpace(raw)
	raw = unquoteGitPath(raw)
	if raw == "/dev/null" {
		return raw
	}
	if strings.HasPrefix(raw, "a/") {
		return raw[2:]
	}
	if strings.HasPrefix(raw, "b/") {
		return raw[2:]
	}
	return raw
}

func unquoteGitPath(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if unq, err := strconv.Unquote(s); err == nil {
			return unq
		}
	}
	return s
}

func stripDiffPrefix(s, prefix string) string {
	s = unquoteGitPath(s)
	return strings.TrimPrefix(s, prefix)
}

func parseHunkHeader(line string) (Hunk, error) {
	// Format: @@ -oldStart[,oldCount] +newStart[,newCount] @@[ optional header]
	endIdx := strings.Index(line[3:], " @@")
	if endIdx < 0 {
		return Hunk{}, fmt.Errorf("malformed hunk header %q", line)
	}
	rangePart := strings.TrimSpace(line[3 : 3+endIdx])
	header := strings.TrimSpace(line[3+endIdx+3:])
	fields := strings.Fields(rangePart)
	if len(fields) < 2 || !strings.HasPrefix(fields[0], "-") || !strings.HasPrefix(fields[1], "+") {
		return Hunk{}, fmt.Errorf("malformed hunk ranges %q", line)
	}
	oldStart, oldCount, err := parseRange(fields[0][1:])
	if err != nil {
		return Hunk{}, err
	}
	newStart, newCount, err := parseRange(fields[1][1:])
	if err != nil {
		return Hunk{}, err
	}
	return Hunk{
		OldStart: oldStart,
		OldCount: oldCount,
		NewStart: newStart,
		NewCount: newCount,
		Header:   header,
	}, nil
}

func parseRange(s string) (int, int, error) {
	if comma := strings.IndexByte(s, ','); comma >= 0 {
		start, err := strconv.Atoi(s[:comma])
		if err != nil {
			return 0, 0, fmt.Errorf("invalid range start %q: %w", s, err)
		}
		count, err := strconv.Atoi(s[comma+1:])
		if err != nil {
			return 0, 0, fmt.Errorf("invalid range count %q: %w", s, err)
		}
		return start, count, nil
	}
	start, err := strconv.Atoi(s)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid range start %q: %w", s, err)
	}
	return start, 1, nil
}
