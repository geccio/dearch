// Package render formats search results for terminal output, optionally with
// ANSI colour. It is the single place that decides how a Match becomes text,
// keeping the command layer thin and the formatting logic testable.
package render

import (
	"fmt"
	"io"
	"regexp"
	"sort"

	"github.com/geccio/dearch/internal/search"
)

// ANSI escape sequences. They are only emitted when Options.Color is set.
const (
	colReset = "\x1b[0m"
	colPath  = "\x1b[35m"   // magenta
	colSep   = "\x1b[36m"   // cyan
	colLine  = "\x1b[32m"   // green
	colMatch = "\x1b[1;31m" // bold red
)

// Options controls how matches are rendered.
type Options struct {
	// FilesOnly prints just the paths of files that matched (deduplicated).
	FilesOnly bool
	// CountOnly prints "path:count" per file instead of individual lines.
	CountOnly bool
	// Color enables ANSI colour in the output.
	Color bool
	// Pattern, when set and colour is enabled, is used to highlight the
	// matched substrings within each content line.
	Pattern *regexp.Regexp
}

// Matches writes all matches to w according to opts. Matches are expected to be
// sorted by path then line, as returned by search.Run.
func Matches(w io.Writer, matches []search.Match, opts Options) {
	switch {
	case opts.FilesOnly:
		var last string
		for _, m := range matches {
			if m.Path != last {
				fmt.Fprintln(w, opts.colorize(colPath, m.Path))
				last = m.Path
			}
		}
	case opts.CountOnly:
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
			fmt.Fprintf(w, "%s%s%d\n",
				opts.colorize(colPath, p),
				opts.colorize(colSep, ":"),
				counts[p])
		}
	default:
		for _, m := range matches {
			if m.Line > 0 {
				fmt.Fprintf(w, "%s%s%s%s%s\n",
					opts.colorize(colPath, m.Path),
					opts.colorize(colSep, ":"),
					opts.colorize(colLine, fmt.Sprintf("%d", m.Line)),
					opts.colorize(colSep, ":"),
					opts.highlight(m.Text))
			} else {
				fmt.Fprintln(w, opts.colorize(colPath, m.Path))
			}
		}
	}
}

// colorize wraps s in the given colour when colour is enabled, otherwise
// returns s unchanged.
func (o Options) colorize(color, s string) string {
	if !o.Color {
		return s
	}
	return color + s + colReset
}

// highlight wraps each substring of line that matches o.Pattern in the match
// colour. With colour disabled or no pattern, the line is returned verbatim.
func (o Options) highlight(line string) string {
	if !o.Color || o.Pattern == nil {
		return line
	}
	return o.Pattern.ReplaceAllStringFunc(line, func(s string) string {
		return colMatch + s + colReset
	})
}
