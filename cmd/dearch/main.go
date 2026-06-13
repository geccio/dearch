// Command dearch recursively searches files by name and/or content.
//
// Usage:
//
//	dearch [flags] [path]
//
// Examples:
//
//	dearch -name '\.go$' .
//	dearch -content 'TODO' src/
//	dearch -name '\.md$' -content 'deprecated'
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"regexp"
	"time"

	"github.com/geccio/dearch/internal/render"
	"github.com/geccio/dearch/internal/search"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr *os.File) int {
	fs := flag.NewFlagSet("dearch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		namePat    = fs.String("name", "", "regular expression matched against file base names")
		contentPat = fs.String("content", "", "regular expression matched against file contents")
		ignoreCase = fs.Bool("i", false, "case-insensitive matching for both -name and -content")
		word       = fs.Bool("w", false, "match -content only at word boundaries")
		line       = fs.Bool("x", false, "match -content only against whole lines")
		invert     = fs.Bool("v", false, "select lines that do NOT match -content")
		onlyMatch  = fs.Bool("o", false, "print only the matched part of each line, one per match")
		maxDepth   = fs.Int("max-depth", 0, "limit recursion to this many directory levels (0 = unlimited)")
		hidden     = fs.Bool("hidden", false, "include hidden files and directories")
		symlinks   = fs.Bool("symlinks", false, "include symlinked files")
		gitignore  = fs.Bool("gitignore", true, "honour .gitignore files and skip .git directories (use -gitignore=false to disable)")
		allFiles   = fs.Bool("a", false, "search binary files too (by default they are skipped during content matching)")
		filesOnly  = fs.Bool("l", false, "print only the paths of files with matches, one per line")
		countOnly  = fs.Bool("c", false, "print only a count of matching lines per file")
		color      = fs.String("color", "auto", "colourise output: auto, always, or never")
		after      = fs.Int("A", 0, "print this many lines of context after each match")
		before     = fs.Int("B", 0, "print this many lines of context before each match")
		around     = fs.Int("C", 0, "print this many lines of context before and after each match")
		showVer    = fs.Bool("version", false, "print version and exit")
		showStats  = fs.Bool("stats", false, "print a search summary to stderr when finished")
		workers    = fs.Int("workers", 0, "number of concurrent content scanners (0 = number of CPUs)")
		maxSize    = fs.Int64("max-size", 10<<20, "skip content matching for files larger than this many bytes (0 = no limit)")
	)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "dearch recursively searches files by name and/or content.\n\n")
		fmt.Fprintf(stderr, "Usage: dearch [flags] [path ...]\n")
		fmt.Fprintf(stderr, "A path of \"-\" reads from standard input (requires -content).\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if *showVer {
		fmt.Fprintf(stdout, "dearch %s\n", version)
		return 0
	}

	if *namePat == "" && *contentPat == "" {
		fmt.Fprintln(stderr, "dearch: at least one of -name or -content is required")
		fs.Usage()
		return 2
	}
	if *filesOnly && *countOnly {
		fmt.Fprintln(stderr, "dearch: -l and -c are mutually exclusive")
		return 2
	}
	useColor, ok := resolveColor(*color, stdout)
	if !ok {
		fmt.Fprintf(stderr, "dearch: invalid -color value %q (want auto, always, or never)\n", *color)
		return 2
	}
	if *after < 0 || *before < 0 || *around < 0 {
		fmt.Fprintln(stderr, "dearch: context line counts (-A, -B, -C) must be non-negative")
		return 2
	}
	if *maxDepth < 0 {
		fmt.Fprintln(stderr, "dearch: -max-depth must be non-negative")
		return 2
	}
	if *onlyMatch && *invert {
		fmt.Fprintln(stderr, "dearch: -o and -v are mutually exclusive")
		return 2
	}
	// -C N is shorthand for -A N -B N; an explicit -A/-B still wins when larger.
	ctxBefore := max(*before, *around)
	ctxAfter := max(*after, *around)

	var st search.Stats
	opts := search.Options{
		IncludeHidden:  *hidden,
		FollowSymlinks: *symlinks,
		MaxFileSize:    *maxSize,
		SkipBinary:     !*allFiles,
		Workers:        *workers,
		UseGitignore:   *gitignore,
		Before:         ctxBefore,
		After:          ctxAfter,
		Invert:         *invert,
		OnlyMatching:   *onlyMatch,
		MaxDepth:       *maxDepth,
		Stats:          &st,
	}

	// Positional arguments are search roots; "-" means standard input.
	var fsRoots []string
	useStdin := false
	for _, a := range fs.Args() {
		if a == "-" {
			useStdin = true
		} else {
			fsRoots = append(fsRoots, a)
		}
	}
	if len(fsRoots) == 0 && !useStdin {
		fsRoots = []string{"."}
	}
	opts.Roots = fsRoots

	var err error
	if opts.NamePattern, err = compile(*namePat, *ignoreCase, false, false); err != nil {
		fmt.Fprintf(stderr, "dearch: invalid -name pattern: %v\n", err)
		return 2
	}
	if opts.ContentPattern, err = compile(*contentPat, *ignoreCase, *word, *line); err != nil {
		fmt.Fprintf(stderr, "dearch: invalid -content pattern: %v\n", err)
		return 2
	}
	if useStdin && opts.ContentPattern == nil {
		fmt.Fprintln(stderr, "dearch: reading from stdin (-) requires -content")
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	start := time.Now()
	var matches []search.Match
	if len(fsRoots) > 0 {
		matches, err = search.Run(ctx, opts)
	}
	matchCount, filesMatched, filesSearched := st.Matches, st.FilesMatched, st.FilesSearched

	if useStdin {
		sm, serr := search.ScanReader(ctx, "(standard input)", os.Stdin, opts)
		matches = append(matches, sm...)
		filesSearched++
		if len(sm) > 0 {
			filesMatched++
		}
		for _, m := range sm {
			if !m.Context {
				matchCount++
			}
		}
		if serr != nil && serr != context.Canceled && err == nil {
			err = serr
		}
	}

	render.Matches(stdout, matches, render.Options{
		FilesOnly: *filesOnly,
		CountOnly: *countOnly,
		Color:     useColor,
		Pattern:   opts.ContentPattern,
		Grouped:   (ctxBefore > 0 || ctxAfter > 0) && !*onlyMatch,
	})

	if *showStats {
		fmt.Fprintf(stderr, "dearch: %d matches in %d files (%d searched) in %s\n",
			matchCount, filesMatched, filesSearched, time.Since(start).Round(time.Microsecond))
	}

	if err != nil && err != context.Canceled {
		fmt.Fprintf(stderr, "dearch: %v\n", err)
		return 1
	}
	if len(matches) == 0 {
		return 1 // grep convention: no matches is a non-zero exit
	}
	return 0
}

// resolveColor decides whether to emit ANSI colour. "auto" enables colour only
// when stdout is a terminal and NO_COLOR is unset. The boolean is false for an
// unrecognised mode.
func resolveColor(mode string, stdout *os.File) (use bool, ok bool) {
	switch mode {
	case "always":
		return true, true
	case "never":
		return false, true
	case "auto":
		if os.Getenv("NO_COLOR") != "" {
			return false, true
		}
		return isTerminal(stdout), true
	default:
		return false, false
	}
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// compile returns nil for an empty pattern so the search package treats it as
// "unset" rather than "match everything". word wraps the pattern in word
// boundaries and line anchors it to a whole line; line takes precedence.
func compile(pat string, ignoreCase, word, line bool) (*regexp.Regexp, error) {
	if pat == "" {
		return nil, nil
	}
	switch {
	case line:
		pat = "^(?:" + pat + ")$"
	case word:
		pat = `\b(?:` + pat + `)\b`
	}
	if ignoreCase {
		pat = "(?i)" + pat
	}
	return regexp.Compile(pat)
}
