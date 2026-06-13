package ignore

import (
	"os"
	"path/filepath"
	"testing"
)

// setup writes the given files (relative path -> content) under a temp root
// and returns the root.
func setup(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestBasicPatterns(t *testing.T) {
	root := setup(t, map[string]string{
		".gitignore": "*.log\nbuild/\n/root-only.txt\n",
	})
	m := New(root)

	cases := []struct {
		path  string
		isDir bool
		want  bool
	}{
		{"app.log", false, true},            // *.log matches at root
		{"sub/app.log", false, true},        // and at any depth
		{"app.txt", false, false},           // not matched
		{"build", true, true},               // dir-only pattern, is a dir
		{"build", false, false},             // same name but a file: not matched
		{"root-only.txt", false, true},      // anchored to root
		{"sub/root-only.txt", false, false}, // anchored: not matched deeper
	}
	for _, c := range cases {
		got := m.Match(filepath.Join(root, filepath.FromSlash(c.path)), c.isDir)
		if got != c.want {
			t.Errorf("Match(%q, dir=%v) = %v, want %v", c.path, c.isDir, got, c.want)
		}
	}
}

func TestNegation(t *testing.T) {
	root := setup(t, map[string]string{
		".gitignore": "*.tmp\n!keep.tmp\n",
	})
	m := New(root)

	if !m.Match(filepath.Join(root, "a.tmp"), false) {
		t.Error("a.tmp should be ignored")
	}
	if m.Match(filepath.Join(root, "keep.tmp"), false) {
		t.Error("keep.tmp should be re-included by negation")
	}
}

func TestNestedGitignore(t *testing.T) {
	root := setup(t, map[string]string{
		".gitignore":     "*.log\n",
		"sub/.gitignore": "!important.log\nlocal.txt\n",
	})
	m := New(root)

	// Parent rule still ignores logs in sub...
	if !m.Match(filepath.Join(root, "sub", "debug.log"), false) {
		t.Error("sub/debug.log should be ignored by root rule")
	}
	// ...but the nested negation re-includes important.log.
	if m.Match(filepath.Join(root, "sub", "important.log"), false) {
		t.Error("sub/important.log should be re-included by nested rule")
	}
	// Nested-only rule does not leak up to the root.
	if m.Match(filepath.Join(root, "local.txt"), false) {
		t.Error("root local.txt should not be ignored by nested rule")
	}
	if !m.Match(filepath.Join(root, "sub", "local.txt"), false) {
		t.Error("sub/local.txt should be ignored by nested rule")
	}
}

func TestDoubleStar(t *testing.T) {
	root := setup(t, map[string]string{
		".gitignore": "a/**/b\n**/node_modules\n",
	})
	m := New(root)

	if !m.Match(filepath.Join(root, "a", "x", "y", "b"), false) {
		t.Error("a/**/b should match a/x/y/b")
	}
	if !m.Match(filepath.Join(root, "a", "b"), false) {
		t.Error("a/**/b should match a/b (zero dirs)")
	}
	if !m.Match(filepath.Join(root, "deep", "nested", "node_modules"), true) {
		t.Error("**/node_modules should match at any depth")
	}
}

func TestCommentsAndBlanks(t *testing.T) {
	root := setup(t, map[string]string{
		".gitignore": "# a comment\n\n  \nsecret\n",
	})
	m := New(root)

	if !m.Match(filepath.Join(root, "secret"), false) {
		t.Error("secret should be ignored")
	}
	if m.Match(filepath.Join(root, "comment"), false) {
		t.Error("comment lines must not create rules")
	}
}

func TestNoGitignore(t *testing.T) {
	root := setup(t, map[string]string{"file.txt": "x"})
	m := New(root)
	if m.Match(filepath.Join(root, "file.txt"), false) {
		t.Error("nothing should be ignored without a .gitignore")
	}
}
