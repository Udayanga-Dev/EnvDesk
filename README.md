# EnvDesk

EnvDesk audits dotenv configuration, flags potential secret exposure, and captures local webhooks. The CLI and offline browser workbench ship in one Go binary for Windows, macOS, and Linux.

## Quick start

Run `envdesk` with no arguments or double-click `envdesk.exe` to open the workbench. It binds to `127.0.0.1:4950` and moves to the next available port when needed. The console shows the active URLs and stays open until Ctrl+C.

| Command | Operation |
| --- | --- |
| `envdesk audit [dir] [--json]` | Compare dotenv keys, scan for secret indicators, and report project `.gitignore` coverage. |
| `envdesk diff [dir] [--json]` | Show the key matrix and missing or extra keys relative to the reference file. |
| `envdesk sync [dir]` | Generate or replace `.env.example` using keys and comments from `.env`. |
| `envdesk hook [--port 4950]` | Run the webhook receiver. Use port `0` to let the OS choose a port. |
| `envdesk ui [dir]` | Open the workbench with an initial project directory and start the webhook receiver. |
| `envdesk version` | Print version, commit, OS, architecture, and license. |

```sh
envdesk audit ./service --json
envdesk diff ./service
envdesk sync ./service
envdesk ui ./service
envdesk hook --port 4950
```

With the receiver running, send a request from another terminal. Use the URL shown in the console if the workbench selected a different port.

```sh
curl 'http://127.0.0.1:4950/hook/demo?source=cli' \
  -H 'Content-Type: application/json' \
  -d '{"event":"demo"}'
```

## Architecture

```text
envdesk
  |
  +-- audit / diff / sync --> dotenv engine --> local project files
  |
  +-- ui / hook --> net/http (127.0.0.1)
        |
        +-- /          --> embedded HTML, CSS, and JavaScript
        +-- /api/*     --> dotenv engine and capture reader
        +-- /hook[/..] --> request ring buffer and console log
```

- Directory commands default to the current working directory. EnvDesk scans regular files named `.env*` in that folder. The reference is `.env.example` when present, then `.env`, then the first discovered file in matrix order. Cells show PRESENT, MISSING, or EMPTY. Drift counts keys that are missing or extra relative to the reference.
- The parser supports `export` assignments, quoted and multiline quoted values, and inline comments. Each dotenv file can be up to 4 MiB. Sync stages a complete template before replacing the target, preserves comments and line endings, and writes every assignment value as `""`.
- Audit reports heuristic token, credential, and entropy signals. Its text and JSON output omit assignment values. Ignore coverage reflects project `.gitignore` rules, including applicable parent rules in a Git worktree. Unignored private dotenv files and secret signals in the shareable `.env.example` are critical findings. A successful scan exits with status 0 and includes findings in its report.
- The workbench masks values until **Show values** is selected. Use the directory input to switch projects and the theme control to switch between Aluminum and Carbon.
- The receiver accepts GET, POST, PUT, and DELETE at `/hook` and its subpaths. It retains the latest 100 requests in memory and logs captures as JSON lines. Each capture includes the timestamp, headers, query parameters, response status, and up to 1 MiB of body data. Larger bodies return HTTP 413 with a truncated capture. The workbench shows formatted JSON and the raw body when available.

## Build and release

Use Go 1.25 or newer. The application has no third-party Go dependencies.

```sh
go mod tidy
go test ./...
CGO_ENABLED=0 go build -o envdesk .
```

On Windows PowerShell, set `$env:CGO_ENABLED = '0'` and run `go build -o envdesk.exe .`.

Pushing a `v*` tag runs the Windows, macOS, and Linux test jobs. The release job cross-builds four binaries and publishes them with `SHA256SUMS.txt`.

[MIT License](LICENSE)
