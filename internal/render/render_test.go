package render

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/geccio/dearch/internal/search"
)

func render(matches []search.Match, opts Options) string {
	var b bytes.Buffer
	Matches(&b, matches, opts)
	return b.String()
}

func TestDefaultPlain(t *testing.T) {
	got := render([]search.Match{
		{Path: "a.go", Line: 3, Text: "func main"},
		{Path: "b.go"},
	}, Options{})
	want := "a.go:3:func main\nb.go\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFilesOnlyDeduplicates(t *testing.T) {
	got := render([]search.Match{
		{Path: "a.go", Line: 1, Text: "x"},
		{Path: "a.go", Line: 5, Text: "y"},
		{Path: "b.go", Line: 2, Text: "z"},
	}, Options{FilesOnly: true})
	want := "a.go\nb.go\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCountOnly(t *testing.T) {
	got := render([]search.Match{
		{Path: "a.go", Line: 1, Text: "x"},
		{Path: "a.go", Line: 5, Text: "y"},
		{Path: "b.go", Line: 2, Text: "z"},
	}, Options{CountOnly: true})
	want := "a.go:2\nb.go:1\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestNoColorMeansNoEscapes(t *testing.T) {
	got := render([]search.Match{{Path: "a.go", Line: 1, Text: "needle here"}},
		Options{Pattern: regexp.MustCompile("needle")})
	if strings.Contains(got, "\x1b[") {
		t.Fatalf("plain output must not contain ANSI escapes: %q", got)
	}
}

func TestContextSeparators(t *testing.T) {
	// A context line uses '-' separators; non-contiguous hunks get "--".
	got := render([]search.Match{
		{Path: "f", Line: 2, Text: "b", Context: true},
		{Path: "f", Line: 3, Text: "MATCH"},
		{Path: "f", Line: 4, Text: "a", Context: true},
		{Path: "f", Line: 9, Text: "MATCH"}, // gap -> separator
	}, Options{Grouped: true})

	want := "f-2-b\nf:3:MATCH\nf-4-a\n--\nf:9:MATCH\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestNoSeparatorWithoutGrouping(t *testing.T) {
	// Without Grouped, non-adjacent matches do not get "--" separators.
	got := render([]search.Match{
		{Path: "f", Line: 1, Text: "MATCH"},
		{Path: "f", Line: 9, Text: "MATCH"},
	}, Options{})
	want := "f:1:MATCH\nf:9:MATCH\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCountIgnoresContextLines(t *testing.T) {
	got := render([]search.Match{
		{Path: "f", Line: 1, Text: "x", Context: true},
		{Path: "f", Line: 2, Text: "MATCH"},
		{Path: "f", Line: 3, Text: "y", Context: true},
	}, Options{CountOnly: true})
	if got != "f:1\n" {
		t.Fatalf("count should ignore context lines, got %q", got)
	}
}

func TestColorHighlightsMatch(t *testing.T) {
	got := render([]search.Match{{Path: "a.go", Line: 1, Text: "a needle b"}},
		Options{Color: true, Pattern: regexp.MustCompile("needle")})

	if !strings.Contains(got, colMatch+"needle"+colReset) {
		t.Errorf("matched substring should be wrapped in match colour: %q", got)
	}
	if !strings.Contains(got, colPath+"a.go"+colReset) {
		t.Errorf("path should be wrapped in path colour: %q", got)
	}
	// Non-matching text must survive intact.
	if !strings.Contains(got, "a ") || !strings.Contains(got, " b") {
		t.Errorf("surrounding text should be preserved: %q", got)
	}
}
