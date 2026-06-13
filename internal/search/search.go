// Package search implements recursive file searching by name and content.
package search

import (
	"bufio"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Options configures a search run.
type Options struct {
	// Root is the directory to search from. Defaults to "." when empty.
	Root string
	// NamePattern, when set, is a regular expression matched against each
	// file's base name. Empty means "match any name".
	NamePattern *regexp.Regexp
	// ContentPattern, when set, is a regular expression matched against the
	// lines of each file. Empty means "do not inspect file contents".
	ContentPattern *regexp.Regexp
	// IncludeHidden controls whether dot-files and dot-directories are
	// traversed. When false they are skipped entirely.
	IncludeHidden bool
	// FollowSymlinks reports symlinked entries in addition to regular files.
	// Symlinked directories are never traversed to avoid cycles.
	FollowSymlinks bool
	// MaxFileSize, when greater than zero, skips content matching for files
	// larger than this many bytes. Name matches are unaffected.
	MaxFileSize int64
}

// Match describes a single search result. When the search was name-only,
// Line is zero and Text is empty.
type Match struct {
	Path string
	Line int
	Text string
}

// ErrNoCriteria is returned by Run when neither a name nor a content pattern
// is supplied, since that would match every file with no useful output.
var ErrNoCriteria = errors.New("search: at least one of NamePattern or ContentPattern is required")

// Run walks Options.Root and returns matches. The walk stops early if ctx is
// cancelled, returning ctx.Err() alongside any matches found so far.
func Run(ctx context.Context, opts Options) ([]Match, error) {
	if opts.NamePattern == nil && opts.ContentPattern == nil {
		return nil, ErrNoCriteria
	}

	root := opts.Root
	if root == "" {
		root = "."
	}

	var matches []Match
	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// Skip unreadable entries rather than aborting the whole walk.
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}

		name := d.Name()
		if !opts.IncludeHidden && isHidden(name) && path != root {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			return nil
		}

		// Resolve the entry kind. Symlinks are only considered when explicitly
		// requested, and never followed into for traversal.
		if d.Type()&fs.ModeSymlink != 0 && !opts.FollowSymlinks {
			return nil
		}
		if !d.Type().IsRegular() && d.Type()&fs.ModeSymlink == 0 {
			return nil
		}

		if opts.NamePattern != nil && !opts.NamePattern.MatchString(name) {
			return nil
		}

		// Name-only search: a name match is a result on its own.
		if opts.ContentPattern == nil {
			matches = append(matches, Match{Path: path})
			return nil
		}

		found, scanErr := scanContent(ctx, path, opts)
		if scanErr != nil {
			return nil // unreadable file, skip
		}
		matches = append(matches, found...)
		return nil
	})

	if walkErr != nil {
		return matches, walkErr
	}
	return matches, ctx.Err()
}

func scanContent(ctx context.Context, path string, opts Options) ([]Match, error) {
	if opts.MaxFileSize > 0 {
		if info, err := os.Stat(path); err == nil && info.Size() > opts.MaxFileSize {
			return nil, nil
		}
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []Match
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	line := 0
	for scanner.Scan() {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		line++
		text := scanner.Text()
		if opts.ContentPattern.MatchString(text) {
			out = append(out, Match{Path: path, Line: line, Text: text})
		}
	}
	if err := scanner.Err(); err != nil {
		return out, err
	}
	return out, nil
}

func isHidden(name string) bool {
	return strings.HasPrefix(name, ".") && name != "." && name != ".."
}
