# CFX

A command-line helper for Codeforces problems. It creates local workspaces,
downloads sample tests, runs C++ solutions with local debugging and sanitizers,
syncs/commits solutions, and recommends problems.

## Install

```sh
go install ./cmd/cfx
```

Or build locally:

```sh
go build -o cfx ./cmd/cfx
```

## Configuration

`cfx` resolves configuration in this order:

1. Environment variables (`CFX_DIR`, `CFX_HANDLE`, `CFX_OPEN_SUBMIT`)
2. Walking up parent directories from the current directory for `.cfx`, then `.env`
   (relative `CFX_DIR` paths are resolved relative to that file's directory)
3. `~/.config/cfx/config` (and `os.UserConfigDir()/cfx/config`)

Example `.cfx` or `~/.config/cfx/config`:

```sh
CFX_DIR=codeforces
CFX_HANDLE=your_handle
CFX_OPEN_SUBMIT=false
```

When your shell is inside `<CFX_DIR>/<contest>/<index>` (for example `codeforces/2276/A`),
`cfx setup`, `cfx test`, `cfx submit`, and `cfx save` infer the problem ID automatically.

## Templates

When creating `solution.cpp`, `cfx` loads the first existing template:

1. `<CFX_DIR>/.template.cpp`
2. `<parent-of-CFX_DIR>/template.cpp` (or `.template.cpp`)
3. Built-in fallback template

Templates support Go `text/template` placeholders: `{{.Name}}`, `{{.ID}}`,
`{{.ContestID}}`, `{{.Index}}`, and `{{.URL}}`.

## Usage

```sh
cfx 71A
cfx setup [ID] [--no-open]
cfx contest 2276 [--no-open]
cfx test [ID] [--timeout 2s] [--ignore-case] [--eps 1e-6]
cfx submit [ID] [--open] [--no-open]
cfx save [ID]
cfx sync [ID...] [--all]
cfx status [ID] [--test] [--handle HANDLE]
cfx recommend [HANDLE] [--tag dp] [--rating 1200-1500] [--limit 10] [--sort popular|solved|random|newest] [--include-local]
cfx listen [--port 10043] [--once]
```

- `cfx <ID>` / `cfx setup [ID]`: creates `<CFX_DIR>/<contest>/<index>/`, scrapes sample
  cases (`in*.txt`, `out*.txt`), creates `solution.cpp` if absent, and opens the problem page.
- `cfx contest <CONTEST_ID>`: scaffolds all problems in a round at once.
- `cfx test [ID]`: compiles `solution.cpp` into a temporary directory with `-std=c++20 -DLOCAL -Wall -Wextra -fsanitize=address,undefined`,
  runs sample cases and input-only scratch files (`inN.txt` without `outN.txt`, or `*.in`),
  prints captured `stderr` (`dbg(...)`), enforces a per-test timeout, and shows an expected-vs-actual diff on failure.
- `cfx submit [ID]`: copies `solution.cpp` to the clipboard (and with `--open` / `CFX_OPEN_SUBMIT=true`, opens the contest submit page with problem index prefilled).
- `cfx save [ID]`: runs `cfx test` and, only if all graded tests pass, stages `solution.cpp` and sample files and commits `Solve <ID>: <Name>`.
- `cfx sync [ID...]`: backfills missing sample cases for existing folders in `<CFX_DIR>`.
- `cfx status [ID]`: displays local sample presence, cached/live test status, git state, and Codeforces verdict (when `CFX_HANDLE` or `--handle` is set).
- `cfx recommend [HANDLE]`: suggests unsolved problems filtered by rating/tag and local workspace presence, ranked using problem solved counts.
- `cfx listen`: runs a local Competitive Companion listener on `127.0.0.1:10043` to set up problems directly from the browser.

The Codeforces problem cache (`problems.json`) and test status cache (`test-cache.json`)
are stored under `cfx/` in the OS user cache directory.

