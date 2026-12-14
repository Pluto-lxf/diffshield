package diffparse

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseEmpty(t *testing.T) {
	files, err := ParseString("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(files) != 0 {
		t.Fatalf("expected 0 files, got %d", len(files))
	}
}

func TestParseMultiHunkRenameAndBinary(t *testing.T) {
	raw := `diff --git a/pkg/foo.go b/pkg/foo.go
index 1111111..2222222 100644
--- a/pkg/foo.go
+++ b/pkg/foo.go
@@ -10,3 +10,4 @@ func a() {
 	x := 1
-	oldCall()
+	newCall()
+	extraCall()
 	return
@@ -40 +41,2 @@ func b() {
-	return nil
+	return err
+	// trailing
\ No newline at end of file
diff --git a/old name.txt b/new name.txt
similarity index 90%
rename from old name.txt
rename to new name.txt
--- a/old name.txt
+++ b/new name.txt
@@ -1 +1 @@
-hello
+world
diff --git a/assets/logo.png b/assets/logo.png
new file mode 100644
Binary files /dev/null and b/assets/logo.png differ
diff --git a/removed.go b/removed.go
deleted file mode 100644
--- a/removed.go
+++ /dev/null
@@ -1,2 +0,0 @@
-package removed
-var x = 1
`

	files, err := ParseString(raw)
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	if len(files) != 4 {
		t.Fatalf("expected 4 files, got %d", len(files))
	}

	// File 0: multi-hunk Go file
	f0 := files[0]
	if f0.Path() != "pkg/foo.go" {
		t.Fatalf("unexpected path: %q", f0.Path())
	}
	if len(f0.Hunks) != 2 {
		t.Fatalf("expected 2 hunks, got %d", len(f0.Hunks))
	}
	added := f0.AddedLineNumbers()
	for _, expected := range []int{11, 12, 41, 42} {
		if !added[expected] {
			t.Errorf("expected line %d to be marked added; got %v", expected, added)
		}
	}
	if len(added) != 4 {
		t.Errorf("expected exactly 4 added lines, got %v", added)
	}

	// File 1: renamed file with spaces
	f1 := files[1]
	if !f1.IsRenamed || f1.OldPath != "old name.txt" || f1.NewPath != "new name.txt" {
		t.Fatalf("unexpected rename metadata: %+v", f1)
	}

	// File 2: binary file
	f2 := files[2]
	if !f2.IsBinary || !f2.IsNew {
		t.Fatalf("expected new binary file, got %+v", f2)
	}

	// File 3: deleted file
	f3 := files[3]
	if !f3.IsDeleted || f3.Path() != "removed.go" {
		t.Fatalf("expected deleted file removed.go, got %+v", f3)
	}
}

func TestParseMalformedHunkHeaderReturnsError(t *testing.T) {
	raw := `diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ malformed hunk header
+line
`
	if _, err := ParseString(raw); err == nil {
		t.Fatal("expected error for malformed hunk header, got nil")
	}
}

func TestParseLargeScaleAndLongLines(t *testing.T) {
	// >1,200 files plus a >100KB single line to ensure streaming parser never truncates or overflows.
	var sb strings.Builder
	longToken := strings.Repeat("a", 120*1024)
	for i := 0; i < 1250; i++ {
		fmt.Fprintf(&sb, "diff --git a/dir/file_%04d.go b/dir/file_%04d.go\n", i, i)
		fmt.Fprintf(&sb, "--- a/dir/file_%04d.go\n+++ b/dir/file_%04d.go\n", i, i)
		fmt.Fprintf(&sb, "@@ -1,1 +1,2 @@\n package p\n")
		if i == 0 {
			fmt.Fprintf(&sb, "+var big = %q\n", longToken)
		} else {
			fmt.Fprintf(&sb, "+var v%d = %d\n", i, i)
		}
	}

	files, err := ParseString(sb.String())
	if err != nil {
		t.Fatalf("ParseString large diff failed: %v", err)
	}
	if len(files) != 1250 {
		t.Fatalf("expected 1250 files, got %d", len(files))
	}
	if len(files[0].Hunks[0].Lines[1].Content) < 120*1024 {
		t.Fatalf("long line truncated: got len %d", len(files[0].Hunks[0].Lines[1].Content))
	}
}

func TestFromNewFile(t *testing.T) {
	fd := FromNewFile("sub/app.go", []byte("package app\r\nfunc main() {}\r\n"))
	if !fd.IsNew || fd.IsBinary || fd.Path() != "sub/app.go" {
		t.Fatalf("unexpected FileDiff: %+v", fd)
	}
	added := fd.AddedLineNumbers()
	if !added[1] || !added[2] || len(added) != 2 {
		t.Fatalf("expected lines 1 and 2 added, got %v", added)
	}

	bin := FromNewFile("bin.dat", []byte{0x89, 0x50, 0x4E, 0x47, 0x00, 0x01})
	if !bin.IsBinary || len(bin.Hunks) != 0 {
		t.Fatalf("expected binary FileDiff with 0 hunks, got %+v", bin)
	}
}
