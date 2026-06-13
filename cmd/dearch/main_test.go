package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runCLI invokes run with the given args, optional stdin, and captures stdout,
// stderr, and the exit code. Output goes to temp files (not terminals), so
// -color=auto resolves to no colour and output is deterministic.
func runCLI(t *testing.T, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	outF, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	errF, err := os.CreateTemp(t.TempDir(), "err")
	if err != nil {
		t.Fatal(err)
	}

	if stdin != "" {
		inF, err := os.CreateTemp(t.TempDir(), "in")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := inF.WriteString(stdin); err != nil {
			t.Fatal(err)
		}
		if _, err := inF.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		old := os.Stdin
		os.Stdin = inF
		defer func() { os.Stdin = old }()
	}

	code = run(args, outF, errF)

	if _, err := outF.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if _, err := errF.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	o, _ := io.ReadAll(outF)
	e, _ := io.ReadAll(errF)
	return string(o), string(e), code
}

// fixture writes a small tree and returns its root.
func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"a.txt":          "alpha needle\nbeta\n",
		"b.go":           "package main\n",
		"deep/c.txt":     "gamma needle\n",
		"deep/sub/d.txt": "delta needle\n",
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
	return root
}

func TestCLINoCriteria(t *testing.T) {
	_, stderr, code := runCLI(t, "", t.TempDir())
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if !strings.Contains(stderr, "at least one of -name or -content") {
		t.Errorf("unexpected stderr: %q", stderr)
	}
}

func TestCLIVersion(t *testing.T) {
	stdout, _, code := runCLI(t, "", "-version")
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if stdout != "dearch "+version+"\n" {
		t.Errorf("stdout = %q, want %q", stdout, "dearch "+version+"\n")
	}
}

func TestCLIContentSearch(t *testing.T) {
	root := fixture(t)
	stdout, _, code := runCLI(t, "", "-content", "needle", root)
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if strings.Count(stdout, "needle") != 3 {
		t.Errorf("want 3 needle lines, got: %q", stdout)
	}
}

func TestCLINameSearch(t *testing.T) {
	root := fixture(t)
	stdout, _, code := runCLI(t, "", "-name", `\.go$`, root)
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if !strings.Contains(stdout, "b.go") || strings.Contains(stdout, "a.txt") {
		t.Errorf("unexpected output: %q", stdout)
	}
}

func TestCLINoMatchExitCode(t *testing.T) {
	root := fixture(t)
	stdout, _, code := runCLI(t, "", "-content", "zzz-not-present", root)
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if stdout != "" {
		t.Errorf("want empty stdout, got %q", stdout)
	}
}

func TestCLIMutuallyExclusiveFlags(t *testing.T) {
	cases := [][]string{
		{"-content", "x", "-l", "-c", "."},
		{"-content", "x", "-o", "-v", "."},
	}
	for _, args := range cases {
		_, stderr, code := runCLI(t, "", args...)
		if code != 2 {
			t.Errorf("args %v: exit = %d, want 2 (stderr=%q)", args, code, stderr)
		}
	}
}

func TestCLIValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"bad color", []string{"-content", "x", "-color", "bogus", "."}},
		{"bad content regex", []string{"-content", "[", "."}},
		{"bad name regex", []string{"-name", "(", "."}},
		{"negative context", []string{"-content", "x", "-A", "-1", "."}},
		{"negative depth", []string{"-content", "x", "-max-depth", "-1", "."}},
		{"stdin without content", []string{"-name", "x", "-"}},
	}
	for _, c := range cases {
		_, _, code := runCLI(t, "", c.args...)
		if code != 2 {
			t.Errorf("%s: exit = %d, want 2", c.name, code)
		}
	}
}

func TestCLIMultiplePaths(t *testing.T) {
	a := t.TempDir()
	b := t.TempDir()
	os.WriteFile(filepath.Join(a, "x.txt"), []byte("needle\n"), 0o644)
	os.WriteFile(filepath.Join(b, "y.txt"), []byte("needle\n"), 0o644)

	stdout, _, code := runCLI(t, "", "-content", "needle", a, b)
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if strings.Count(stdout, "needle") != 2 {
		t.Errorf("want matches from both roots, got: %q", stdout)
	}
}

func TestCLIStdin(t *testing.T) {
	stdout, _, code := runCLI(t, "one\ntwo needle\nthree\n", "-content", "needle", "-")
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if !strings.Contains(stdout, "(standard input):2:two needle") {
		t.Errorf("unexpected stdin output: %q", stdout)
	}
}

func TestCLIOnlyMatching(t *testing.T) {
	stdout, _, code := runCLI(t, "ab12cd34\n", "-content", `\d+`, "-o", "-")
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if !strings.Contains(stdout, ":1:12") || !strings.Contains(stdout, ":1:34") {
		t.Errorf("want substrings 12 and 34, got: %q", stdout)
	}
}

func TestCLIInvert(t *testing.T) {
	stdout, _, code := runCLI(t, "keep\ndrop\nkeep\n", "-content", "drop", "-v", "-")
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if strings.Count(stdout, "keep") != 2 || strings.Contains(stdout, "drop") {
		t.Errorf("invert output unexpected: %q", stdout)
	}
}

func TestCLIMaxDepth(t *testing.T) {
	root := fixture(t)
	// Depth 2 reaches a.txt (depth 1) and deep/c.txt (depth 2) but not
	// deep/sub/d.txt (depth 3).
	stdout, _, code := runCLI(t, "", "-content", "needle", "-max-depth", "2", root)
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if strings.Contains(stdout, "d.txt") {
		t.Errorf("max-depth 2 should exclude deep/sub/d.txt, got: %q", stdout)
	}
	if !strings.Contains(stdout, "c.txt") {
		t.Errorf("max-depth 2 should include deep/c.txt, got: %q", stdout)
	}

	// Depth 1 excludes everything in subdirectories.
	shallow, _, _ := runCLI(t, "", "-content", "needle", "-max-depth", "1", root)
	if strings.Contains(shallow, "c.txt") || !strings.Contains(shallow, "a.txt") {
		t.Errorf("max-depth 1 should include only a.txt, got: %q", shallow)
	}
}

func TestCLICountAndFilesOnly(t *testing.T) {
	root := fixture(t)
	countOut, _, _ := runCLI(t, "", "-content", "needle", "-c", root)
	if !strings.Contains(countOut, "a.txt:1") {
		t.Errorf("count output unexpected: %q", countOut)
	}
	listOut, _, _ := runCLI(t, "", "-content", "needle", "-l", root)
	if strings.Contains(listOut, ":") {
		t.Errorf("-l output should be bare paths, got: %q", listOut)
	}
}

func TestCLIStats(t *testing.T) {
	root := fixture(t)
	_, stderr, code := runCLI(t, "", "-content", "needle", "-stats", root)
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if !strings.Contains(stderr, "3 matches in 3 files") {
		t.Errorf("stats line unexpected: %q", stderr)
	}
}
