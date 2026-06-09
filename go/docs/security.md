# Security Posture

This prototype targets trusted or controlled environments.

## Trust boundaries

```mermaid
flowchart TB
  I[Linear issue fields] --> O[Symphony control process]
  F[WORKFLOW.md trusted policy/hooks] --> O
  O --> V[Canonical workspace validation]
  V --> W[Per-issue workspace]
  W --> H[Hook process group]
  W --> C[Codex process group]
  C --> E[Untrusted protocol/events]
  E --> O
```

- `WORKFLOW.md` and hooks are trusted administrative code.
- Issue fields, repository contents, protocol payloads, and tool requests are not trusted.
- Workspace keys are sanitized and issue workspaces must be canonical descendants of a non-root workspace root.
- Ownership markers prevent two issue IDs from silently sharing a sanitized path.
- Hooks receive issue data through environment variables, use bounded output, have deadlines, and run in their own process groups.
- Codex protocol stdout is separate from bounded diagnostic stderr.
- Approval, user-input, and unsupported tool requests fail closed instead of waiting indefinitely.
- Linear credentials are resolved through environment variables and registered for log redaction.

## Residual risk

Workspace validation and process groups are not an OS sandbox and cannot prevent a trusted hook or an agent with host permissions from accessing other host resources. Filesystem checks also cannot eliminate every time-of-check/time-of-use race against a concurrent privileged attacker. Run as a dedicated unprivileged user, restrict workspace-root permissions, minimize credentials and network access, and configure Codex sandbox policy independently.

## Hardened lifecycle guarantees

- A newly created workspace is usable only after `after_create` succeeds and a prepared marker is written; failed creation is removed before the error is returned.
- `after_run` is attempted once a workspace has been prepared, including failures in `before_run`, prompt rendering, or agent execution.
- Terminal reconciliation cancels the process group, waits for the runner to exit, then removes the workspace; label removal cancels without deleting reusable state.
- Retry timers retain the issue claim and perform a fresh tracker eligibility check before dispatch.
- TERM-to-KILL escalation and the final reap wait are bounded. A process that cannot be reaped is reported rather than blocking the host indefinitely.
- Logging handlers are treated as fallible: a handler panic is contained and a redacted fallback record is written to stderr.
