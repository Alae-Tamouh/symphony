# Specification Status

This is a working vertical prototype, not a full conformance claim.

| Area | Status | Notes |
|---|---|---|
| Workflow path/front matter/config defaults | Implemented for the shared contract | The strict dependency-free parser accepts the repository workflow schema used by `elixir/WORKFLOW.md`, canonical `LINEAR_API_KEY` fallback, policy maps, block/inline lists, and hook blocks. Arbitrary YAML anchors/tags are not supported. |
| Dynamic workflow reload | Partial | Reload occurs at poll boundaries with last-known-good fallback; immediate filesystem watching is deferred. |
| Polling and bounded concurrency | Implemented | Single state-owner loop, deterministic sort, claims, attempt generations, and global/per-state concurrency. |
| Tracker candidate/state/terminal operations | Implemented | Fake and read-only paginated Linear adapters exist; external compatibility requires validation. |
| Workspace and hooks | Implemented | Sanitization, canonical containment, ownership markers, four hooks, timeout, process groups, and cleanup. TOCTOU residual risk is documented. |
| Prompt rendering | Implemented for the shared contract | Strict Liquid-compatible variables plus nested `if`/`else` blocks, lowercase issue fields, nullable attempt, and continuation guidance. Unsupported tags and unknown variables fail closed. |
| Codex app-server | Partial / requires real validation | JSONL JSON-RPC, initialize/initialized, thread/start or resume, turn/start, events, interaction rejection, deadlines, and process cleanup. Exact installed-version compatibility must be smoke tested. |
| Retry and reconciliation | Implemented for prototype scope | Capped categorized retries, fresh retry preflight, reason-aware cancellation, post-exit terminal cleanup, asynchronous effects, bounded shutdown, and same-thread continuation are covered deterministically. Durable restart recovery remains deferred. |
| Structured logs | Implemented | `slog`, context fields, bounded child diagnostics, known-secret redaction. Rich token/rate-limit aggregation is deferred. |
| Deterministic harness | Implemented | The no-network vertical test launches a fake app-server subprocess through the real Codex adapter and is supplemented by lifecycle, descendant termination, malformed/interleaved/interactive protocol, workflow compatibility, hook, workspace, and redaction tests. |
| HTTP dashboard/API | Deferred | Optional extension. |
| SSH workers | Deferred | Appendix A extension. |
| Durable retry/session state | Deferred | Restart recovery relies on tracker/filesystem observation. |
| `linear_graphql` client tool | Deferred | No client-side tools are advertised. |
| Tracker writes | Deferred | The scheduler remains read-only. |
| Multiple tracker adapters | Deferred | Interface exists; only Linear and deterministic fake are provided. |
| Symphony-provided OS sandbox | Not included | Rely on deployment isolation and Codex policy in addition to workspace/process controls. |
| Production soak/load qualification | Deferred | No production readiness claim. |

## Codex protocol verification

The adapter was aligned on June 7, 2026 with the official Codex App Server documentation at <https://developers.openai.com/codex/app-server>: stdio JSONL omits the `jsonrpc` field, startup sends `initialize` then `initialized`, work uses `thread/start`/`thread/resume` and `turn/start`, and `turn/completed` terminates the turn. The environment did not contain a `codex` binary, so version-generated schemas (`codex app-server generate-json-schema`) and a real authenticated turn remain unvalidated.

The prototype launches configured hooks and Codex commands through `sh -c` rather than a login shell. This avoids host login-profile side effects while preserving repository-defined shell scripts; deployments that depend on Bash-specific syntax should invoke Bash explicitly in the configured script/command.
