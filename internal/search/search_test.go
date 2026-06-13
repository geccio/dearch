package search

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// writeTree creates a small fixture directory tree and returns its root.
func writeTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"alpha.txt":          "hello world\nfoo bar\n",
		"beta.go":            "package main\nfunc main() {}\n",
		"sub/gamma.txt":      "another hello\n",
		"sub/delta.md":       "no match here\n",
		".hidden/secret.txt": "hello hidden\n",
	}
	for rel, content := range files {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestRunRequiresCriteria(t *testing.T) {
	_, err := Run(context.Background(), Options{Root: t.TempDir()})
	if err != ErrNoCriteria {
		t.Fatalf("want ErrNoCriteria, got %v", err)
	}
}

func TestNameSearch(t *testing.T) {
	root := writeTree(t)
	got, err := Run(context.Background(), Options{
		Root:        root,
		NamePattern: regexp.MustCompile(`\.txt$`),
	})
	if err != nil {
		t.Fatal(err)
	}
	// alpha.txt, sub/gamma.txt, sub/delta.md? no — only .txt. Hidden skipped.
	if len(got) != 2 {
		t.Fatalf("want 2 name matches, got %d: %v", len(got), got)
	}
	for _, m := range got {
		if m.Line != 0 || m.Text != "" {
			t.Errorf("name-only match should have empty line/text: %+v", m)
		}
	}
}

func TestContentSearch(t *testing.T) {
	root := writeTree(t)
	got, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`hello`),
	})
	if err != nil {
		t.Fatal(err)
	}
	// alpha.txt line 1, sub/gamma.txt line 1. Hidden excluded by default.
	if len(got) != 2 {
		t.Fatalf("want 2 content matches, got %d: %v", len(got), got)
	}
}

func TestIncludeHidden(t *testing.T) {
	root := writeTree(t)
	got, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`hello`),
		IncludeHidden:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("want 3 matches with hidden, got %d: %v", len(got), got)
	}
}

func TestNameAndContent(t *testing.T) {
	root := writeTree(t)
	got, err := Run(context.Background(), Options{
		Root:           root,
		NamePattern:    regexp.MustCompile(`gamma`),
		ContentPattern: regexp.MustCompile(`hello`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("want 1 match, got %d: %v", len(got), got)
	}
	if got[0].Line != 1 {
		t.Errorf("want line 1, got %d", got[0].Line)
	}
}

func TestMaxFileSize(t *testing.T) {
	root := writeTree(t)
	got, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`hello`),
		MaxFileSize:    1, // every file exceeds this, so no content scanned
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("want 0 matches under tiny size cap, got %d: %v", len(got), got)
	}
}

func TestSkipBinary(t *testing.T) {
	root := t.TempDir()
	// A text file and a "binary" file both containing the pattern bytes.
	if err := os.WriteFile(filepath.Join(root, "text.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bin.dat"), []byte("hello\x00world"), 0o644); err != nil {
		t.Fatal(err)
	}

	withSkip, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`hello`),
		SkipBinary:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(withSkip) != 1 || filepath.Base(withSkip[0].Path) != "text.txt" {
		t.Fatalf("SkipBinary should match only text.txt, got %v", withSkip)
	}

	without, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`hello`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(without) != 2 {
		t.Fatalf("without SkipBinary should match both files, got %v", without)
	}
}

func TestResultsAreSorted(t *testing.T) {
	root := writeTree(t)
	got, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`hello`),
		IncludeHidden:  true,
		Workers:        4,
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(got); i++ {
		if got[i-1].Path > got[i].Path {
			t.Fatalf("results not sorted by path: %q before %q", got[i-1].Path, got[i].Path)
		}
	}
}

func TestUseGitignore(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		".gitignore":    "*.log\nbuild/\n",
		"keep.txt":      "needle\n",
		"app.log":       "needle\n",
		"build/out.txt": "needle\n",
		"src/main.go":   "needle\n",
		"src/debug.log": "needle\n",
		".git/config":   "needle\n",
	}
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`needle`),
		IncludeHidden:  true, // ensure .git is skipped by gitignore logic, not hidden logic
		UseGitignore:   true,
	})
	if err != nil {
		t.Fatal(err)
	}

	var bases []string
	for _, m := range got {
		bases = append(bases, filepath.Base(m.Path))
	}
	// Expect only keep.txt and src/main.go; logs, build/, and .git/ excluded.
	if len(got) != 2 {
		t.Fatalf("want 2 matches, got %d: %v", len(got), bases)
	}
	want := map[string]bool{"keep.txt": true, "main.go": true}
	for _, b := range bases {
		if !want[b] {
			t.Errorf("unexpected match %q (should have been gitignored)", b)
		}
	}
}

func TestContextLines(t *testing.T) {
	root := t.TempDir()
	content := "l1\nl2\nMATCH\nl4\nl5\n"
	if err := os.WriteFile(filepath.Join(root, "f.txt"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`MATCH`),
		Before:         1,
		After:          1,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Expect line 2 (before, context), line 3 (match), line 4 (after, context).
	if len(got) != 3 {
		t.Fatalf("want 3 lines, got %d: %+v", len(got), got)
	}
	want := []struct {
		line    int
		text    string
		context bool
	}{
		{2, "l2", true},
		{3, "MATCH", false},
		{4, "l4", true},
	}
	for i, w := range want {
		if got[i].Line != w.line || got[i].Text != w.text || got[i].Context != w.context {
			t.Errorf("line %d: got %+v, want %v", i, got[i], w)
		}
	}
}

func TestOverlappingContextNoDuplicates(t *testing.T) {
	root := t.TempDir()
	// Two matches one line apart: their context windows overlap.
	content := "a\nMATCH\nb\nMATCH\nc\n"
	if err := os.WriteFile(filepath.Join(root, "f.txt"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`MATCH`),
		Before:         1,
		After:          1,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Lines 1..5 each appear exactly once, in order, no duplicates.
	if len(got) != 5 {
		t.Fatalf("want 5 distinct lines, got %d: %+v", len(got), got)
	}
	for i := 1; i < len(got); i++ {
		if got[i].Line <= got[i-1].Line {
			t.Fatalf("lines not strictly increasing / duplicated: %+v", got)
		}
	}
}

func TestMultipleRoots(t *testing.T) {
	a := t.TempDir()
	b := t.TempDir()
	if err := os.WriteFile(filepath.Join(a, "x.txt"), []byte("needle\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b, "y.txt"), []byte("needle\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Run(context.Background(), Options{
		Roots:          []string{a, b},
		ContentPattern: regexp.MustCompile(`needle`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 matches across both roots, got %d: %v", len(got), got)
	}
}

func TestStats(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"a.txt", "b.txt", "c.txt"} {
		body := "no match\n"
		if f != "c.txt" {
			body = "hit\nhit\n" // two matching lines each in a and b
		}
		if err := os.WriteFile(filepath.Join(root, f), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var stats Stats
	_, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`hit`),
		Stats:          &stats,
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesSearched != 3 {
		t.Errorf("FilesSearched = %d, want 3", stats.FilesSearched)
	}
	if stats.FilesMatched != 2 {
		t.Errorf("FilesMatched = %d, want 2", stats.FilesMatched)
	}
	if stats.Matches != 4 {
		t.Errorf("Matches = %d, want 4", stats.Matches)
	}
	if stats.Elapsed <= 0 {
		t.Errorf("Elapsed should be positive, got %v", stats.Elapsed)
	}
}

func TestScanReader(t *testing.T) {
	in := strings.NewReader("alpha\nbeta needle\ngamma\n")
	got, err := ScanReader(context.Background(), "(stdin)", in, Options{
		ContentPattern: regexp.MustCompile(`needle`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Path != "(stdin)" || got[0].Line != 2 {
		t.Fatalf("unexpected stdin result: %+v", got)
	}
}

func TestScanReaderRequiresContent(t *testing.T) {
	_, err := ScanReader(context.Background(), "(stdin)", strings.NewReader("x"), Options{})
	if err != ErrNoCriteria {
		t.Fatalf("want ErrNoCriteria, got %v", err)
	}
}

func TestInvert(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "f.txt"), []byte("keep\ndrop\nkeep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`drop`),
		Invert:         true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 non-matching lines, got %d: %v", len(got), got)
	}
	for _, m := range got {
		if m.Text != "keep" {
			t.Errorf("inverted result should be a non-matching line, got %q", m.Text)
		}
	}
}

func TestOnlyMatching(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "f.txt"), []byte("ab12cd34\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`\d+`),
		OnlyMatching:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 substring matches, got %d: %v", len(got), got)
	}
	if got[0].Text != "12" || got[1].Text != "34" {
		t.Errorf("want substrings 12,34 in order, got %q,%q", got[0].Text, got[1].Text)
	}
}

func TestMaxDepth(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"top.txt":        "needle\n",
		"a/mid.txt":      "needle\n",
		"a/b/deep.txt":   "needle\n",
		"a/b/c/deep.txt": "needle\n",
	}
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Depth 1 => only top.txt (root's direct file); subdirs are not descended.
	got, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`needle`),
		MaxDepth:       1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || filepath.Base(got[0].Path) != "top.txt" {
		t.Fatalf("MaxDepth 1: want only top.txt, got %d: %v", len(got), got)
	}

	// Depth 2 adds a/mid.txt but still excludes a/b/deep.txt and deeper.
	got2, err := Run(context.Background(), Options{
		Root:           root,
		ContentPattern: regexp.MustCompile(`needle`),
		MaxDepth:       2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got2) != 2 {
		t.Fatalf("MaxDepth 2: want 2 matches (top.txt, a/mid.txt), got %d: %v", len(got2), got2)
	}
}

func TestContextCancellation(t *testing.T) {
	root := writeTree(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Run(ctx, Options{
		Root:        root,
		NamePattern: regexp.MustCompile(`.`),
	})
	if err != context.Canceled {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}
