# dearch

`dearch` is a small, dependency-free command-line tool for recursively
searching files by **name**, by **content**, or both. Think of it as a focused
cross between `find -name` and `grep -r`, built as a single static Go binary.
By default it honours `.gitignore` files and skips `.git/`, so results stay
focused on the files you actually track.

## Install

Download a prebuilt binary for your platform from the
[releases page](https://github.com/geccio/dearch/releases) (Linux, macOS, and
Windows; amd64 and arm64), or install with Go:

```sh
go install github.com/geccio/dearch/cmd/dearch@latest
```

Or build from source:

```sh
go build -o dearch ./cmd/dearch
```

Check the version with `dearch -version`.

## Usage

```
dearch [flags] [path ...]
```

If no path is given, the current directory is searched. Multiple paths may be
supplied, and a path of `-` reads from standard input (which requires
`-content`):

```sh
git diff | dearch -content '^\+' -
```

### Flags

| Flag         | Description                                                            |
| ------------ | ---------------------------------------------------------------------- |
| `-name`      | Regular expression matched against each file's base name.             |
| `-content`   | Regular expression matched against file contents (line by line).      |
| `-i`         | Case-insensitive matching for both `-name` and `-content`.            |
| `-w`         | Match `-content` only at word boundaries.                            |
| `-x`         | Match `-content` only against whole lines.                           |
| `-v`         | Select lines that do *not* match `-content`.                         |
| `-o`         | Print only the matched part of each line, one per match.             |
| `-max-depth` | Limit recursion to this many directory levels (0 = unlimited).        |
| `-A`         | Print this many lines of context after each match.                   |
| `-B`         | Print this many lines of context before each match.                  |
| `-C`         | Print this many lines of context before and after each match.        |
| `-l`         | Print only the paths of files with matches.                          |
| `-c`         | Print only a count of matching lines per file.                       |
| `-color`     | Colourise output: `auto` (default), `always`, or `never`.            |
| `-a`         | Search binary files too (skipped during content matching by default). |
| `-gitignore` | Honour `.gitignore` files and skip `.git/` (default on; `-gitignore=false` to disable). |
| `-hidden`    | Include hidden files and directories (skipped by default).            |
| `-symlinks`  | Include symlinked files (symlinked dirs are never traversed).         |
| `-workers`   | Number of concurrent content scanners (0 = number of CPUs).          |
| `-stats`     | Print a search summary (matches, files, elapsed) to stderr.          |
| `-max-size`  | Skip content matching for files larger than N bytes (default 10 MiB). |

At least one of `-name` or `-content` must be provided. `-l` and `-c` are
mutually exclusive.

### Examples

Find all Go source files:

```sh
dearch -name '\.go$'
```

Find every line containing `TODO` under `src/`:

```sh
dearch -content 'TODO' src/
```

Find `deprecated` only inside Markdown files, case-insensitively:

```sh
dearch -name '\.md$' -content 'deprecated' -i
```

List just the files that contain `panic(`:

```sh
dearch -content 'panic\(' -l
```

Count `TODO` occurrences per file:

```sh
dearch -content 'TODO' -c
```

Show two lines of context around each `panic`:

```sh
dearch -content 'panic' -C 2
```

Context lines are printed grep-style: match lines use `path:line:text` and
context lines use `path-line-text`, with `--` separating non-adjacent hunks.

## Output

- **Name-only** matches print the file path: `path/to/file`
- **Content** matches print `path:line:matched text` (grep-style)

When writing to a terminal, output is colourised by default (paths, line
numbers, and the matched substring). Colour is disabled automatically when
output is piped, when `NO_COLOR` is set, or with `-color=never`; force it on
with `-color=always`.

## Exit codes

| Code | Meaning                          |
| ---- | -------------------------------- |
| `0`  | At least one match was found.    |
| `1`  | No matches, or a runtime error.  |
| `2`  | Invalid flags or usage.          |

## Limitations

- Only per-directory `.gitignore` files are honoured. Git's global
  `core.excludesfile`, `.git/info/exclude`, and `.ignore` files are not read.
- When mixing stdin (`-`) with file paths, stdin results are printed after the
  file results rather than interleaved in argument order.
- Overlapping search roots (e.g. `dearch ... a a/b`) may report the same file
  more than once.

## Development

```sh
go test ./...
go vet ./...
```

## License

MIT — see [LICENSE](LICENSE).
