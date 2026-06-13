# dearch — Project Handoff

A summary of the `dearch` command-line application: what it is, how it's built,
its current state, and what's left to do. Written to make it easy to pick this
project back up later or in a fresh session.

## Overview

`dearch` is a small, dependency-free CLI for recursively searching files by
**name**, by **content**, or both — a focused cross between `find -name` and
`grep -r`, shipped as a single static Go binary. It respects `.gitignore` by
default and skips `.git/`.

- **Language / toolchain:** Go 1.24
- **Module:** `github.com/geccio/dearch`
- **Entry point:** `cmd/dearch/main.go`
- **Repository:** `geccio/dearch`
- **Working branch:** `claude/improvement-opportunities-8zy51a` (currently the
  repository's default branch)

## Architecture

```
cmd/dearch/        CLI: flag parsing, output mode selection, stdin/multi-path
                   routing, exit codes. Thin layer over the packages below.
internal/search/   Core engine: directory walk, name/content matching,
                   concurrency (worker pool), context lines, stats, ScanReader
                   for stdin.
internal/ignore/   .gitignore matcher: gitignore(5) semantics, hierarchical
                   per-directory rules, lazy caching.
internal/render/   Output formatting: plain / -l / -c, ANSI colour, match
                   highlighting, grep-style context separators.
```

Design notes:
- Directory traversal is single-threaded; content scanning is parallelised
  across a worker pool (`-workers`). Results are sorted deterministically
  (stable sort by path then line) so output is reproducible.
- The line/context scanner is reader-based (`scanReaderLines`), shared between
  files and stdin via the exported `search.ScanReader`.
- Ignored directories are pruned with `fs.SkipDir`, matching git's rule that a
  negation cannot re-include a file under an excluded directory.

## Features / flags

| Flag         | Purpose                                                          |
| ------------ | --------------------------------------------------------------- |
| `-name`      | Regexp matched against file base names.                         |
| `-content`   | Regexp matched against file contents (line by line).            |
| `-i`         | Case-insensitive matching.                                      |
| `-w`         | Word-boundary matching for `-content`.                          |
| `-x`         | Whole-line matching for `-content`.                             |
| `-v`         | Invert: select non-matching lines.                             |
| `-o`         | Only-matching: print each matched substring.                    |
| `-A`/`-B`/`-C` | Context lines (after / before / around).                     |
| `-l`         | List matching file paths only.                                  |
| `-c`         | Count matches per file.                                         |
| `-color`     | `auto` (default) / `always` / `never`; honours `NO_COLOR`.      |
| `-a`         | Include binary files (skipped by default).                      |
| `-gitignore` | Honour `.gitignore` + skip `.git/` (default on).               |
| `-hidden`    | Include dotfiles/dotdirs.                                       |
| `-symlinks`  | Include symlinked files.                                        |
| `-max-depth` | Limit recursion depth (ripgrep semantics; 0 = unlimited).      |
| `-workers`   | Concurrent content scanners (0 = NumCPU).                       |
| `-max-size`  | Skip content matching above N bytes (default 10 MiB).          |
| `-stats`     | Print a summary (matches/files/elapsed) to stderr.            |
| `-version`   | Print version (stamped at build time).                         |

Paths: accepts multiple positional roots; `-` reads stdin (requires
`-content`). Exit codes follow grep: `0` match, `1` no match/runtime error,
`2` usage error.

## Quality status

- **Tests:** all green under `go test -race ./...`.
- **Coverage:** render 100%, search ~91%, ignore ~91%, cmd/dearch ~87%.
- **Lint:** `gofmt` clean, `go vet ./...` clean.
- **CI** (`.github/workflows/ci.yml`): gofmt check, vet, race tests, build,
  and a `goreleaser check` job validating the release config.
- **Releases** (`.github/workflows/release.yml` + `.goreleaser.yaml`):
  GoReleaser builds linux/darwin/windows × amd64/arm64 on `v*` tags, with
  checksums and a generated changelog.

## Commit history (this branch)

1. Bootstrap dearch: a recursive file search CLI in Go
2. Add concurrency, binary skipping, output modes, and release workflow
3. Add .gitignore awareness (on by default)
4. Add colourised output with -color and TTY auto-detection
5. Adopt GoReleaser for releases and add -version
6. Add grep-style context lines (-A, -B, -C)
7. Add multiple paths, stdin, --stats, and -w/-x
8. Add -v/-o/-max-depth, CLI test suite, and document limitations

## Known limitations

- Only per-directory `.gitignore` is read (no global `core.excludesfile`,
  `.git/info/exclude`, or `.ignore`).
- With mixed stdin + file paths, stdin results print after file results rather
  than interleaved in argument order.
- Overlapping search roots may report a file more than once.

## Open items (need owner action)

- **Pull request not opened.** The repo started empty, so there is no separate
  base branch; all history lives on
  `claude/improvement-opportunities-8zy51a` (the default branch). Opening a PR
  requires first creating a `main` base branch, which needs an explicit push to
  `main` — blocked by sandbox policy without owner authorization. Options:
  authorize the push, create `main` via the GitHub UI, or skip the PR (the work
  is already the default branch).
- **Homebrew tap** (optional): GoReleaser can publish a formula once a
  `geccio/homebrew-tap` repo exists.

## Possible future work

- Respect global/nested ignore files (`.ignore`, `core.excludesfile`).
- `-m` (max matches per file), additional grep-compatible flags.
- Merge stdin results in argument order; de-duplicate overlapping roots.

## How to build, test, and run

```sh
go build -o dearch ./cmd/dearch     # build
go test -race ./...                  # test
./dearch -content 'TODO' -C 2 .      # example: TODO with 2 lines context
```
