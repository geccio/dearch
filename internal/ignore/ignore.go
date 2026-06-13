// Package ignore implements .gitignore-style matching with hierarchical,
// per-directory rule files, following gitignore(5) semantics:
//
//   - Blank lines and lines beginning with '#' are ignored.
//   - A leading '!' negates a pattern, re-including a previously excluded path.
//   - A trailing '/' restricts the match to directories.
//   - A leading '/' (or any '/' before the final character) anchors the pattern
//     to the directory containing the .gitignore file; otherwise it matches at
//     any depth.
//   - '*' matches anything but '/', '?' matches a single non-'/' character, and
//     '**' matches across directory separators.
//   - The last matching pattern decides a path's fate.
//
// Rules are loaded lazily per directory and cached, so a single Matcher can be
// reused across an entire tree walk.
package ignore

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type rule struct {
	re      *regexp.Regexp
	negate  bool
	dirOnly bool
}

// Matcher answers ignore queries for paths beneath a fixed root, loading and
// caching .gitignore files on demand. It is not safe for concurrent use.
type Matcher struct {
	root  string
	cache map[string][]rule // keyed by directory, relative-to-root rules
}

// New returns a Matcher rooted at root.
func New(root string) *Matcher {
	return &Matcher{root: root, cache: map[string][]rule{}}
}

// Match reports whether the entry at path (which must be at or below the root)
// is ignored. isDir indicates whether the entry is a directory, which matters
// for directory-only patterns.
//
// All .gitignore files from the root down to the entry's own directory are
// consulted, shallowest first, and the last matching rule wins.
func (m *Matcher) Match(path string, isDir bool) bool {
	rel, err := filepath.Rel(m.root, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return false
	}
	rel = filepath.ToSlash(rel)

	ignored := false
	for _, dir := range m.ancestorDirs(path) {
		base, relErr := filepath.Rel(dir, path)
		if relErr != nil {
			continue
		}
		base = filepath.ToSlash(base)
		for _, r := range m.rulesFor(dir) {
			if r.dirOnly && !isDir {
				continue
			}
			if r.re.MatchString(base) {
				ignored = !r.negate
			}
		}
	}
	return ignored
}

// ancestorDirs returns the chain of directories from the root down to the
// entry's parent directory, inclusive of both ends.
func (m *Matcher) ancestorDirs(path string) []string {
	parent := filepath.Dir(path)
	var chain []string
	for {
		chain = append(chain, parent)
		if parent == m.root || parent == filepath.Dir(parent) {
			break
		}
		rel, err := filepath.Rel(m.root, parent)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			break
		}
		parent = filepath.Dir(parent)
	}
	// Reverse so the shallowest directory comes first.
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain
}

// rulesFor returns the parsed rules for the .gitignore in dir, loading and
// caching them on first use. A missing file caches an empty rule set.
func (m *Matcher) rulesFor(dir string) []rule {
	if rules, ok := m.cache[dir]; ok {
		return rules
	}
	rules := loadFile(filepath.Join(dir, ".gitignore"))
	m.cache[dir] = rules
	return rules
}

func loadFile(path string) []rule {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var rules []rule
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		if r, ok := parseLine(scanner.Text()); ok {
			rules = append(rules, r)
		}
	}
	return rules
}

// parseLine converts a single .gitignore line into a rule. The boolean is
// false for blank lines and comments, which produce no rule.
func parseLine(line string) (rule, bool) {
	// Trailing whitespace is ignored unless escaped with a backslash.
	line = trimTrailingSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return rule{}, false
	}

	var r rule
	if strings.HasPrefix(line, "!") {
		r.negate = true
		line = line[1:]
	} else if strings.HasPrefix(line, `\#`) || strings.HasPrefix(line, `\!`) {
		line = line[1:] // unescape a leading '#' or '!'
	}

	if strings.HasSuffix(line, "/") {
		r.dirOnly = true
		line = strings.TrimSuffix(line, "/")
	}
	if line == "" {
		return rule{}, false
	}

	anchored := strings.HasPrefix(line, "/")
	line = strings.TrimPrefix(line, "/")
	if strings.Contains(line, "/") {
		anchored = true
	}

	r.re = regexp.MustCompile(buildRegex(line, anchored))
	return r, true
}

// buildRegex translates a gitignore glob into an anchored Go regexp string
// matching a slash-separated path relative to the .gitignore's directory.
func buildRegex(pat string, anchored bool) string {
	var b strings.Builder
	b.WriteString("^")
	if !anchored {
		// Unanchored patterns match at any depth.
		b.WriteString("(?:.*/)?")
	}

	for i := 0; i < len(pat); i++ {
		c := pat[i]
		switch c {
		case '*':
			if i+1 < len(pat) && pat[i+1] == '*' {
				// "**" — consume the pair and any trailing slash.
				i++
				if i+1 < len(pat) && pat[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?") // "**/" matches zero or more dirs
				} else {
					b.WriteString(".*") // "**" at end matches everything
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '.', '+', '(', ')', '|', '^', '$', '{', '}', '[', ']', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}

	// A match on a directory also covers everything beneath it.
	b.WriteString("(?:/.*)?$")
	return b.String()
}

func trimTrailingSpace(s string) string {
	// Preserve a trailing space that was backslash-escaped.
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		if len(s) >= 2 && s[len(s)-2] == '\\' {
			return s[:len(s)-2] + s[len(s)-1:]
		}
		s = s[:len(s)-1]
	}
	return s
}
