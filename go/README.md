# Symphony Go Prototype

A small, security-conscious Go prototype of the service in [`../SPEC.md`](../SPEC.md). It polls Linear, creates isolated issue workspaces, runs hooks, starts Codex app-server through JSONL JSON-RPC, reconciles issue state, and retries failures. It is intentionally not a full production conformance claim; see [`docs/spec-status.md`](docs/spec-status.md).

## Prerequisites

### Deterministic local assessment

- Go 1.24 or newer
- Linux or macOS
- POSIX `sh`; Bash only if your workflow scripts require it
- permission to create temporary directories, symlinks, and subprocess groups

No Linear account, Codex installation, credentials, or network access is required.

### Real integration

- `LINEAR_API_KEY` with read access to a disposable/test project
- a project slug and required opt-in label
- an installed, authenticated Codex CLI supporting `codex app-server`
- outbound access required by Linear, Codex, repository setup, and package installation
- a dedicated writable workspace root

## Build and test

```bash
cd go
make test
make race
make vet
make build
```

Or run the complete deterministic gate:

```bash
make check
```

The vertical harness is:

```bash
go test -v ./integration -run TestVerticalHarness
```

## Configure and run

Copy `WORKFLOW.example.md`, set a test project and safe hooks, then run:

```bash
export LINEAR_API_KEY=...
go run ./cmd/symphony /absolute/path/to/WORKFLOW.md
```

Without an argument the command reads `./WORKFLOW.md`. `SIGINT` and `SIGTERM` stop scheduling and cancel active runs.

For a credential-free daemon smoke run, set `tracker.kind: fake`; the built-in fake has no issues and demonstrates startup, reload, polling, and shutdown.

## Real smoke test

Only use disposable Linear data and a harmless workflow:

```bash
export SYMPHONY_REAL_SMOKE=1
export SYMPHONY_REAL_WORKFLOW=/absolute/path/to/test-WORKFLOW.md
go test -v ./integration -run TestRealSmoke
```

The test is skipped unless explicitly enabled. Enabling it can incur model usage and execute trusted workflow hooks.

## Security model

Hooks are trusted code. Issue fields, repositories, and agent output are not. The implementation validates workspace containment repeatedly, uses ownership markers, bounds output, redacts registered secrets, separates protocol stdout from stderr, fails closed for interactive requests, and terminates Unix process groups. These controls are not an OS sandbox. Use a dedicated unprivileged account, restricted workspace permissions, minimal credentials, and an appropriate Codex sandbox policy. See [`docs/security.md`](docs/security.md).

## Known limitations

- Workflow parsing covers the strict shared repository schema, including nested policy maps and block/inline lists, but not arbitrary YAML anchors, tags, or custom types.
- Reload occurs on poll boundaries rather than through a filesystem watcher.
- Rich telemetry aggregation, HTTP UI, SSH workers, persistence, tracker writes, and dynamic client tools are not implemented.
- Exact real Linear and Codex-version compatibility needs real smoke validation.

## Troubleshooting

- `tracker.api_key` errors: confirm `$LINEAR_API_KEY` is set and nonempty.
- workspace safety errors: use a non-root directory with no symlink escape.
- Codex startup errors: verify the configured command manually and confirm authentication.
- turn timeout: increase `codex.turn_timeout_ms` only after checking stderr and network access.
- hook timeout: run the script manually inside a disposable workspace and keep `hooks.timeout_ms` bounded.
