// Package search implements recursive file searching by name and content.
package search

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/geccio/dearch/internal/ignore"
)

// Options configures a search run.
type Options struct {
	// Root is the directory to search from. Defaults to "." when empty and
	// Roots is also empty. Ignored when Roots is non-empty.
	Root string
	// Roots, when non-empty, is the list of directories or files to search.
	// Each entry is walked in turn and the combined results are returned
	// sorted by path then line.
	Roots []string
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
	// SkipBinary skips content matching for files that appear to be binary
	// (detected by a NUL byte in the first chunk). Name matches are unaffected.
	SkipBinary bool
	// Workers sets the number of concurrent content scanners. Values <= 0
	// default to runtime.NumCPU().
	Workers int
	// UseGitignore honours .gitignore files found during the walk and always
	// skips ".git" directories.
	UseGitignore bool
	// Before and After request that many context lines around each content
	// match, in the manner of grep -B and -A. They have no effect on
	// name-only searches or when OnlyMatching is set.
	Before int
	After  int
	// Invert reports lines that do NOT match ContentPattern, like grep -v.
	Invert bool
	// OnlyMatching emits one result per matched substring (the substring
	// itself), rather than whole lines, like grep -o. It ignores Invert and
	// context.
	OnlyMatching bool
	// MaxDepth, when greater than zero, limits directory recursion to that many
	// levels below each root (direct children are depth 1).
	MaxDepth int
	// Stats, when non-nil, is populated by Run with a summary of the search.
	Stats *Stats
}

// Stats summarizes a completed search.
type Stats struct {
	// FilesSearched is the number of files whose names or contents were
	// examined (after hidden/gitignore filtering).
	FilesSearched int
	// FilesMatched is the number of distinct files that produced a result.
	FilesMatched int
	// Matches is the total number of matching lines, excluding context lines.
	Matches int
	// Elapsed is the wall-clock duration of the search.
	Elapsed time.Duration
}

// Match describes a single search result. When the search was name-only,
// Line is zero and Text is empty. Context is true for lines emitted only as
// surrounding context (via Options.Before/After) rather than as actual matches.
type Match struct {
	Path    string
	Line    int
	Text    string
	Context bool
}

// ErrNoCriteria is returned by Run when neither a name nor a content pattern
// is supplied, since that would match every file with no useful output.
var ErrNoCriteria = errors.New("search: at least one of NamePattern or ContentPattern is required")

// Run walks each search root and returns matches sorted by path then line. The
// walk stops early if ctx is cancelled, returning ctx.Err() alongside any
// matches found so far. When opts.Stats is non-nil it is populated with a
// summary of the run.
//
// Directory traversal is single-threaded; content scanning is parallelised
// across Options.Workers goroutines.
func Run(ctx context.Context, opts Options) ([]Match, error) {
	start := time.Now()
	if opts.NamePattern == nil && opts.ContentPattern == nil {
		return nil, ErrNoCriteria
	}

	roots := opts.Roots
	if len(roots) == 0 {
		if opts.Root != "" {
			roots = []string{opts.Root}
		} else {
			roots = []string{"."}
		}
	}

	var matches []Match
	searched := 0
	var runErr error
	for _, root := range roots {
		m, n, err := runOne(ctx, root, opts)
		matches = append(matches, m...)
		searched += n
		if err != nil {
			runErr = err
			break
		}
	}

	sortMatches(matches)
	if opts.Stats != nil {
		opts.Stats.FilesSearched = searched
		opts.Stats.Matches, opts.Stats.FilesMatched = summarize(matches)
		opts.Stats.Elapsed = time.Since(start)
	}
	if runErr != nil {
		return matches, runErr
	}
	return matches, ctx.Err()
}

// runOne walks a single root, returning its matches (unsorted) and the number
// of files whose contents or names were examined.
func runOne(ctx context.Context, root string, opts Options) ([]Match, int, error) {
	var ignorer *ignore.Matcher
	if opts.UseGitignore {
		ignorer = ignore.New(root)
	}

	var candidates []string
	var matches []Match
	searched := 0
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

		if ignorer != nil && path != root {
			if d.IsDir() && name == ".git" {
				return fs.SkipDir
			}
			if ignorer.Match(path, d.IsDir()) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
		}

		if d.IsDir() {
			// Prune directories at or beyond the depth limit so their contents
			// are never visited.
			if opts.MaxDepth > 0 && path != root && depthBelow(root, path) >= opts.MaxDepth {
				return fs.SkipDir
			}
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

		searched++

		if opts.NamePattern != nil && !opts.NamePattern.MatchString(name) {
			return nil
		}

		// Name-only search: a name match is a result on its own.
		if opts.ContentPattern == nil {
			matches = append(matches, Match{Path: path})
			return nil
		}
		candidates = append(candidates, path)
		return nil
	})

	if walkErr != nil {
		return matches, searched, walkErr
	}

	if opts.ContentPattern != nil {
		scanned, err := scanAll(ctx, candidates, opts)
		matches = append(matches, scanned...)
		if err != nil {
			return matches, searched, err
		}
	}

	return matches, searched, nil
}

// summarize counts actual (non-context) matches and the number of distinct
// files those matches came from.
func summarize(matches []Match) (total, files int) {
	seen := map[string]bool{}
	for _, m := range matches {
		if !m.Context {
			total++
		}
		if !seen[m.Path] {
			seen[m.Path] = true
			files++
		}
	}
	return total, files
}

// scanAll content-scans the candidate paths using a bounded worker pool.
func scanAll(ctx context.Context, paths []string, opts Options) ([]Match, error) {
	workers := opts.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	if workers > len(paths) {
		workers = len(paths)
	}
	if workers == 0 {
		return nil, nil
	}

	jobs := make(chan string)
	var (
		mu  sync.Mutex
		out []Match
		wg  sync.WaitGroup
	)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for path := range jobs {
				found, err := scanContent(ctx, path, opts)
				if err != nil {
					continue // unreadable file, skip
				}
				if len(found) > 0 {
					mu.Lock()
					out = append(out, found...)
					mu.Unlock()
				}
			}
		}()
	}

	for _, p := range paths {
		if ctx.Err() != nil {
			break
		}
		jobs <- p
	}
	close(jobs)
	wg.Wait()

	return out, ctx.Err()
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

	return scanReaderLines(ctx, path, bufio.NewReader(f), opts)
}

// ScanReader content-searches an arbitrary reader (for example, standard
// input), labelling results with name. It honours the content pattern,
// context, and binary-skipping options; filesystem-specific options such as
// name matching and MaxFileSize do not apply.
func ScanReader(ctx context.Context, name string, r io.Reader, opts Options) ([]Match, error) {
	if opts.ContentPattern == nil {
		return nil, ErrNoCriteria
	}
	return scanReaderLines(ctx, name, bufio.NewReader(r), opts)
}

func scanReaderLines(ctx context.Context, path string, reader *bufio.Reader, opts Options) ([]Match, error) {
	if opts.SkipBinary {
		peek, _ := reader.Peek(8000)
		if bytes.IndexByte(peek, 0) >= 0 {
			return nil, nil
		}
	}

	var out []Match
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	// only-matching emits each matched substring on its own; context and
	// inversion do not apply.
	if opts.OnlyMatching {
		line := 0
		for scanner.Scan() {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			line++
			for _, s := range opts.ContentPattern.FindAllString(scanner.Text(), -1) {
				out = append(out, Match{Path: path, Line: line, Text: s})
			}
		}
		return out, scanner.Err()
	}

	// lastEmitted guards against emitting the same line twice when context
	// windows of nearby matches overlap.
	lastEmitted := 0
	emit := func(n int, text string, isContext bool) {
		if n <= lastEmitted {
			return
		}
		out = append(out, Match{Path: path, Line: n, Text: text, Context: isContext})
		lastEmitted = n
	}

	type lineRec struct {
		n    int
		text string
	}
	var before []lineRec // ring buffer of the last opts.Before lines
	printAfter := 0

	line := 0
	for scanner.Scan() {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		line++
		text := scanner.Text()

		matched := opts.ContentPattern.MatchString(text)
		if opts.Invert {
			matched = !matched
		}

		switch {
		case matched:
			start := line - opts.Before
			for _, r := range before {
				if r.n >= start {
					emit(r.n, r.text, true)
				}
			}
			emit(line, text, false)
			printAfter = opts.After
		case printAfter > 0:
			emit(line, text, true)
			printAfter--
		}

		if opts.Before > 0 {
			before = append(before, lineRec{line, text})
			if len(before) > opts.Before {
				before = before[1:]
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return out, err
	}
	return out, nil
}

// sortMatches orders matches deterministically by path then line so that
// concurrent scanning does not affect output. A stable sort preserves the
// emission order of multiple matches on the same line (e.g. with -o).
func sortMatches(m []Match) {
	sort.SliceStable(m, func(i, j int) bool {
		if m[i].Path != m[j].Path {
			return m[i].Path < m[j].Path
		}
		return m[i].Line < m[j].Line
	})
}

func isHidden(name string) bool {
	return strings.HasPrefix(name, ".") && name != "." && name != ".."
}

// depthBelow reports how many directory levels path sits below root, with
// root's direct children at depth 1.
func depthBelow(root, path string) int {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." {
		return 0
	}
	return strings.Count(rel, string(filepath.Separator)) + 1
}
