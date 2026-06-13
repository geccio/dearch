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
	"sort"

	"github.com/geccio/dearch/internal/search"
)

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
		hidden     = fs.Bool("hidden", false, "include hidden files and directories")
		symlinks   = fs.Bool("symlinks", false, "include symlinked files")
		gitignore  = fs.Bool("gitignore", true, "honour .gitignore files and skip .git directories (use -gitignore=false to disable)")
		allFiles   = fs.Bool("a", false, "search binary files too (by default they are skipped during content matching)")
		filesOnly  = fs.Bool("l", false, "print only the paths of files with matches, one per line")
		countOnly  = fs.Bool("c", false, "print only a count of matching lines per file")
		workers    = fs.Int("workers", 0, "number of concurrent content scanners (0 = number of CPUs)")
		maxSize    = fs.Int64("max-size", 10<<20, "skip content matching for files larger than this many bytes (0 = no limit)")
	)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "dearch recursively searches files by name and/or content.\n\n")
		fmt.Fprintf(stderr, "Usage: dearch [flags] [path]\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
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

	opts := search.Options{
		Root:           ".",
		IncludeHidden:  *hidden,
		FollowSymlinks: *symlinks,
		MaxFileSize:    *maxSize,
		SkipBinary:     !*allFiles,
		Workers:        *workers,
		UseGitignore:   *gitignore,
	}
	if fs.NArg() > 0 {
		opts.Root = fs.Arg(0)
	}

	var err error
	if opts.NamePattern, err = compile(*namePat, *ignoreCase); err != nil {
		fmt.Fprintf(stderr, "dearch: invalid -name pattern: %v\n", err)
		return 2
	}
	if opts.ContentPattern, err = compile(*contentPat, *ignoreCase); err != nil {
		fmt.Fprintf(stderr, "dearch: invalid -content pattern: %v\n", err)
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	matches, err := search.Run(ctx, opts)
	printMatches(stdout, matches, *filesOnly, *countOnly)
	if err != nil && err != context.Canceled {
		fmt.Fprintf(stderr, "dearch: %v\n", err)
		return 1
	}
	if len(matches) == 0 {
		return 1 // grep convention: no matches is a non-zero exit
	}
	return 0
}

// printMatches renders results according to the selected output mode. Matches
// arrive already sorted by path then line.
func printMatches(out *os.File, matches []search.Match, filesOnly, countOnly bool) {
	switch {
	case filesOnly:
		var last string
		for _, m := range matches {
			if m.Path != last {
				fmt.Fprintln(out, m.Path)
				last = m.Path
			}
		}
	case countOnly:
		counts := map[string]int{}
		var order []string
		for _, m := range matches {
			if _, seen := counts[m.Path]; !seen {
				order = append(order, m.Path)
			}
			counts[m.Path]++
		}
		sort.Strings(order)
		for _, p := range order {
			fmt.Fprintf(out, "%s:%d\n", p, counts[p])
		}
	default:
		for _, m := range matches {
			if m.Line > 0 {
				fmt.Fprintf(out, "%s:%d:%s\n", m.Path, m.Line, m.Text)
			} else {
				fmt.Fprintln(out, m.Path)
			}
		}
	}
}

// compile returns nil for an empty pattern so the search package treats it as
// "unset" rather than "match everything".
func compile(pat string, ignoreCase bool) (*regexp.Regexp, error) {
	if pat == "" {
		return nil, nil
	}
	if ignoreCase {
		pat = "(?i)" + pat
	}
	return regexp.Compile(pat)
}
