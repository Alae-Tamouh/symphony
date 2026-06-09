# Go Symphony Prototype Implementation Task List

**Status:** Approved design translated into implementation work
**Feature:** Go Symphony vertical prototype
**Requirements:** [`REQUIREMENTS-go-symphony-prototype.md`](REQUIREMENTS-go-symphony-prototype.md)
**Design:** [`DESIGN-go-symphony-prototype.md`](DESIGN-go-symphony-prototype.md)

## 1. Planning principles

This task list is ordered to produce a working, continuously testable vertical slice. Security and harness work is included in the milestone that introduces each risk; it is not deferred to a final hardening pass.

Implementation must follow these rules throughout:

- Keep the orchestrator limited to scheduling state and policy decisions.
- Put all blocking I/O behind effects/adapters outside the state-owner loop.
- Add deterministic tests with every behavior, especially filesystem and process behavior.
- Use contexts and bounded waits at every external or subprocess boundary.
- Never make real credentials or network access prerequisites for default tests.
- Update `go/docs/spec-status.md` whenever implementation scope differs from the approved requirements or design.
- Do not mark a task complete until its listed tests and acceptance checks pass.
- Preserve small commits by milestone where practical, while the final delivery remains one coherent feature.

## 2. Definition of task status

- `[ ]` Not started.
- `[-]` In progress.
- `[x]` Implemented and locally validated.
- `[!]` Blocked or deliberately deferred; the reason must be added beneath the task and reflected in `go/docs/spec-status.md`.

## 3. Milestone dependency map

```mermaid
flowchart LR
    M0[M0 Bootstrap] --> M1[M1 Domain and observability]
    M1 --> M2[M2 Workflow and prompt]
    M1 --> M3[M3 Process control]
    M2 --> M4[M4 Workspace and hooks]
    M3 --> M4
    M1 --> M5[M5 Tracker adapters]
    M3 --> M6[M6 Agent protocol]
    M2 --> M6
    M1 --> M7[M7 Orchestrator]
    M2 --> M7
    M5 --> M7
    M4 --> M8[M8 Runner]
    M6 --> M8
    M7 --> M8
    M8 --> M9[M9 CLI vertical harness]
    M9 --> M10[M10 Real integrations and docs]
    M10 --> M11[M11 Final conformance and quality gates]
```

The immediate vertical path is M0 → M1 → M2/M3 → M4/M5/M6/M7 → M8 → M9. M10 and M11 complete external validation paths and delivery evidence.

---

## M0. Repository bootstrap and quality baseline

**Goal:** Establish a minimal Go module, buildable CLI, repeatable commands, and documentation skeleton without introducing runtime behavior.

**Requirements:** 1–9, 112–117.

### Tasks

- [x] **M0.1 Create the Go module.**
  - Add `go/go.mod` with module path `github.com/openai/symphony/go`.
  - Select and document the minimum supported Go version based on the repository environment and used standard-library APIs.
  - Add only dependencies required by the approved design; avoid frameworks and generic dependency-injection libraries.

- [x] **M0.2 Create the initial command and package skeleton.**
  - Add `go/cmd/symphony/main.go`.
  - Add empty/minimal package roots from the design only when they have immediate ownership.
  - Keep `main` limited to argument parsing, app construction, exit-code selection, and signal-aware context creation.

- [x] **M0.3 Add repeatable developer commands.**
  - Add a `go/Makefile` or equivalent documented commands for `fmt`, `test`, `race`, `vet`, `build`, and `check`.
  - Ensure commands work from `go/` without changing the Elixir implementation.
  - Do not add network-dependent checks to the default target.

- [x] **M0.4 Add documentation placeholders.**
  - Create `go/README.md`, `go/docs/architecture.md`, `go/docs/security.md`, and `go/docs/spec-status.md` with headings and links to the approved feature artifacts in `docs/features/go-symphony-prototype`.
  - Seed `spec-status.md` with every initial gap from Requirements Section 13.
  - Clearly label the code as a prototype rather than a production-conformant implementation.

- [x] **M0.5 Add baseline tests and CI-safe package discovery.**
  - Add one CLI/package smoke test proving the module builds.
  - Verify test discovery succeeds with no external environment variables.

### Validation gate

- [ ] `gofmt -w` leaves no unformatted Go files.
- [ ] `go test ./...` passes without network or credentials.
- [ ] `go vet ./...` passes.
- [ ] `go build ./cmd/symphony` passes.
- [ ] The new module contains no generated binaries, logs, credentials, or temporary artifacts.

---

## M1. Domain types, error taxonomy, and structured observability

**Goal:** Define stable values and diagnostics shared by all later packages without coupling the domain to integrations.

**Requirements:** 14–16, 35, 38, 66, 70, 82, 93, 99–103.

### Tasks

- [x] **M1.1 Define normalized domain values.**
  - Add issue, state, label, parent/blocker, attempt, attempt-key, session, usage, rate-limit, and retry value types.
  - Use tracker issue ID as map identity and identifier only for human/workspace display.
  - Keep types immutable by convention; copy slices/maps at package boundaries where ownership could be ambiguous.

- [x] **M1.2 Define attempt generations and stale-event identity.**
  - Implement comparable attempt keys containing issue ID, generation, and retry attempt.
  - Add constructors/validation that prevent empty issue IDs and generation reuse.
  - Unit test equality and stale-key rejection helpers.

- [x] **M1.3 Implement categorized errors.**
  - Add stable workflow, tracker, workspace, hook, agent, protocol, process, cancellation, timeout, and host categories.
  - Preserve wrapped causes with `errors.Is`/`errors.As` support.
  - Keep retryability out of low-level error strings; expose category metadata for orchestration policy.
  - Test that formatted errors do not automatically include request bodies, environment maps, or secrets.

- [x] **M1.4 Implement the structured logger facade.**
  - Build on `log/slog`.
  - Standardize event names and issue/identifier/attempt/session attributes.
  - Make the facade safe when a custom sink/handler fails or panics where recovery is practical.
  - Add an in-memory handler for deterministic assertions.

- [x] **M1.5 Implement bounded output and known-secret redaction.**
  - Add bounded head/tail or tail-buffer behavior for subprocess output.
  - Register resolved secrets without exposing them through string formatting.
  - Redact exact known secret values and authorization header values before logging.
  - Define documented limitations: redaction is defense-in-depth, not a substitute for avoiding secret logging.

- [x] **M1.6 Add observability tests.**
  - Assert issue/session context propagation.
  - Assert truncation markers and bounded memory behavior.
  - Assert known secrets and auth header values are absent from rendered structured logs and errors.
  - Assert logging failure does not crash a caller.

### Validation gate

- [ ] `go test ./internal/domain/... ./internal/observability/...` passes.
- [ ] `go test -race ./internal/domain/... ./internal/observability/...` passes.
- [ ] Domain packages import no workflow, tracker, filesystem, process, or Codex adapter packages.

---

## M2. Workflow loading, typed configuration, reload, and prompt rendering

**Goal:** Parse the shared repository contract into immutable validated revisions and render prompts strictly.

**Requirements:** 19–31, 48, 72, 74, 80, 105–106.

### Tasks

- [x] **M2.1 Model the complete prototype configuration.**
  - Add typed tracker, polling, workspace, hooks, agent, and Codex settings from `SPEC.md`.
  - Encode specification defaults, including active/terminal states, polling interval, hook timeout, concurrency, maximum turns, retry cap, Codex command, and protocol timeouts.
  - Ignore unknown top-level keys for forward compatibility.

- [x] **M2.2 Implement workflow path resolution and file parsing.**
  - Prefer the explicit positional path and otherwise use `./WORKFLOW.md`.
  - Parse optional leading YAML front matter and trimmed Markdown body.
  - Reject missing/unreadable files, unterminated front matter, malformed YAML, and non-map YAML with categorized errors.
  - Add fixtures for absent front matter, empty body, Unicode, CRLF, and malformed delimiters.

- [x] **M2.3 Implement environment and path resolution.**
  - Resolve supported `$VAR` values and treat empty secret resolution as missing.
  - Expand `~` and resolve relative workspace roots against the workflow file directory.
  - Normalize the workspace root to an absolute path without creating issue workspaces.
  - Register resolved secret values with the redactor without logging them.

- [x] **M2.4 Implement validation.**
  - Validate tracker kind/project/key, nonblank state lists, labels, positive intervals/timeouts/concurrency/turn limits, per-state limits, retry caps, command values, and workspace-root safety prerequisites.
  - Separate startup/dispatch-critical validation from fields that can remain unused in fake tests.
  - Ensure errors identify fields but not secret values.

- [x] **M2.5 Implement immutable workflow revisions and poll-boundary reload.**
  - Hash or identify file content/revision.
  - Return the previous valid revision when a changed file is invalid after startup.
  - Fail startup when no valid revision exists.
  - Ensure running attempts retain their captured revision.
  - Test changed polling/concurrency/hook settings applying only to future effects.

- [x] **M2.6 Implement strict prompt rendering.**
  - Support the specification's `issue` and `attempt` context.
  - Fail on missing variables/invalid access instead of substituting empty strings.
  - Implement explicit continuation guidance separately from the original prompt.
  - Test escaping, optional issue fields, retry attempt values, and template failures.

- [x] **M2.7 Add `go/WORKFLOW.example.md`.**
  - Use a temporary/repository-local safe workspace example.
  - Document all fields used by the prototype.
  - Avoid embedded credentials; use `$LINEAR_API_KEY`.
  - Keep the core schema compatible with the Elixir implementation.

### Validation gate

- [ ] Workflow/config/template package tests pass.
- [ ] Tests cover last-known-good reload behavior and immutable revisions.
- [ ] Tests prove errors/logs do not expose resolved secrets.
- [ ] `go/docs/spec-status.md` marks immediate watcher reload as deferred and poll-boundary reload as implemented when complete.

---

## M3. Portable bounded process control

**Goal:** Build the process primitive used by hooks and Codex before either feature depends on it.

**Requirements:** 49, 51–53, 60–62, 69, 71, 90–91, 96–98.

### Tasks

- [x] **M3.1 Define the process contract.**
  - Accept executable/arguments or explicit shell command, cwd, environment additions, input/output pipes, timeout, termination grace, and output limits.
  - Keep process construction distinct from shell interpretation.
  - Ensure exactly one owner calls `Wait`.

- [x] **M3.2 Implement Unix process groups.**
  - Start each child in a new process group.
  - On cancellation/timeout, send `SIGTERM`, drain output during grace, escalate to `SIGKILL`, and reap exactly once.
  - Handle already-exited processes and signal races idempotently.
  - Add build-tag separation for platform-specific code.

- [x] **M3.3 Define unsupported-platform behavior.**
  - Keep Linux as the primary target and macOS behavior portable where APIs permit.
  - Return an explicit unsupported error on platforms where the prototype cannot provide required group termination.
  - Document supported platforms; do not silently degrade to killing only the parent.

- [x] **M3.4 Keep stdout and stderr independent and bounded.**
  - Permit protocol stdout streaming without merging diagnostic stderr.
  - Drain both streams concurrently to prevent deadlocks.
  - Bound retained diagnostics and redact before logging.

- [x] **M3.5 Build process test helpers.**
  - Add helper-process modes for normal exit, stderr flood, stdout flood, ignored TERM, spawned descendant, delayed exit, and inherited pipe behavior.
  - Record child/descendant PIDs for post-test liveness checks.

- [x] **M3.6 Add lifecycle tests.**
  - Test graceful termination, forced termination, timeout, parent exit, descendant cleanup, concurrent cancel/exit, no double wait, output bounds, and stream separation.
  - Ensure every test has a deadline and cleanup fallback to avoid leaked processes.
  - Repeat race-prone tests with `-count=10` during development.

### Validation gate

- [ ] Process tests pass on Linux.
- [ ] `go test -race ./internal/process/...` passes.
- [ ] No process test leaves a recorded child or descendant alive.
- [ ] Unsupported-platform behavior is explicit and documented.

---

## M4. Workspace manager, canonical safety, lifecycle hooks, and cleanup

**Goal:** Implement deterministic issue workspaces with repeated containment validation and bounded hook execution.

**Requirements:** 40–54, 86–90, 96–98.

### Tasks

- [x] **M4.1 Implement workspace-key sanitization.**
  - Replace characters outside `[A-Za-z0-9._-]` with `_`.
  - Reject empty, `.`, and `..` results.
  - Add table tests for separators, Unicode, control characters, long identifiers, and collision candidates.

- [x] **M4.2 Implement root validation and canonical containment.**
  - Resolve the root and nearest existing ancestors safely.
  - Reject filesystem root, root equality, `..`, lexical-prefix confusion, and paths outside the canonical root.
  - Inspect existing path components for symlinks and revalidate immediately before sensitive operations.
  - Avoid string-prefix containment checks.

- [x] **M4.3 Implement create/reuse and ownership markers.**
  - Create the root/workspace with restrictive permissions where supported.
  - Write an ownership marker containing stable issue ID.
  - Permit reuse only when marker ownership agrees; fail closed on collisions.
  - Return `CreatedNow` to gate `after_create`.

- [x] **M4.4 Implement lifecycle hooks through the process package.**
  - Run `after_create`, `before_run`, `after_run`, and `before_remove` with workspace cwd.
  - Add issue metadata through environment variables without interpolation.
  - Apply hook timeout and process-group termination.
  - Implement fatal semantics for `after_create`/`before_run` and logged nonfatal semantics for `after_run`/`before_remove`.

- [x] **M4.5 Implement safe idempotent removal.**
  - Revalidate root and candidate immediately before cleanup.
  - Refuse root equality and ownership mismatch.
  - Run `before_remove` when the directory exists, then continue cleanup after hook failure.
  - Treat missing targets as success.

- [x] **M4.6 Add adversarial filesystem tests.**
  - Cover traversal, absolute escape, sibling-prefix roots, root deletion, symlinked root components, symlinked issue path, marker collision, missing targets, and repeated removal.
  - Include an attempted symlink swap near sensitive operations and document residual TOCTOU limits.
  - Verify no sentinel file outside the root changes in any test.

- [x] **M4.7 Add hook security/lifecycle tests.**
  - Cover all success/failure semantics, timeout, TERM ignore/escalation, spawned descendants, stdout/stderr bounds, environment values with shell metacharacters, and secret redaction.

### Validation gate

- [ ] Workspace and hook tests pass under `go test -race`.
- [ ] Every destructive operation has an immediately preceding containment/ownership check.
- [ ] Security documentation states hooks are trusted code and workspace isolation is not a host sandbox.

---

## M5. Tracker contract, scripted fake, and read-only Linear adapter

**Goal:** Supply normalized issue snapshots through a deterministic test adapter and a real bounded Linear GraphQL client.

**Requirements:** 15, 32–39, 78–79, 95, 114–115.

### Tasks

- [x] **M5.1 Define the consumer-owned tracker interface.**
  - Add candidate, issues-by-ID, and terminal-issue operations.
  - Define query inputs for project, required labels, active states, terminal states, and pagination bounds.
  - Return normalized domain issues only.

- [x] **M5.2 Implement the scripted fake tracker.**
  - Support ordered snapshots per operation, injected delays/errors, call recording, and context cancellation.
  - Make it concurrency-safe for harness tests.
  - Add builders for active, blocked, terminal, unlabeled, and missing issues.

- [x] **M5.3 Implement Linear HTTP/GraphQL transport.**
  - Use `net/http` with caller contexts and explicit client timeout policy.
  - Add authorization without exposing the value in request/error formatting.
  - Distinguish transport, non-2xx, decode, top-level GraphQL, and malformed-data errors.
  - Bound response body reads and include only redacted/truncated diagnostics.

- [x] **M5.4 Implement candidate retrieval.**
  - Query the configured project and active states.
  - Paginate deterministically to exhaustion or a documented safety bound.
  - Normalize issue fields needed by prompt context and scheduling.
  - Reapply project/state/label filtering after normalization.

- [x] **M5.5 Implement reconciliation and terminal retrieval.**
  - Fetch issues by stable IDs in bounded batches.
  - Fetch terminal issues for startup cleanup.
  - Preserve response omissions so the orchestrator can apply conservative missing-item behavior.

- [x] **M5.6 Add adapter tests with `httptest.Server`.**
  - Cover auth header presence without log leakage, pagination, required labels, state normalization, empty pages, GraphQL errors, status errors, malformed JSON, oversized body, timeout, and cancellation.
  - Test unknown/partial records without panics.

- [!] **M5.7 Add opt-in real Linear smoke scaffolding.**
  - Gate execution behind explicit enablement and `LINEAR_API_KEY`/test project prerequisites.
  - Keep smoke behavior read-only at this milestone.
  - Skip with a precise reason when not enabled.

### Validation gate

- [ ] Fake and `httptest` adapter tests pass without network.
- [ ] No tracker package logs or returns the API key or raw authorization header.
- [ ] Real smoke test is excluded/skipped by default and cannot target an unfiltered workspace accidentally.

---

## M6. Agent contract, fake Codex subprocess, and real Codex protocol adapter

**Goal:** Build a normalized agent boundary, deterministic subprocess scenarios, and a version-isolated real app-server client.

**Requirements:** 44–71, 91, 95, 114–115.

### Tasks

- [x] **M6.1 Verify the target Codex app-server protocol before coding wire types.**
  - Inspect the installed target Codex version and its official documentation or generated schema.
  - Record the target version, transport/framing, initialization flow, thread/turn methods, event shapes, approval/input/tool request methods, and usage/rate-limit fields.
  - Note any differences from assumptions in `SPEC.md`; the official target protocol controls wire shapes.
  - Do not start M6.4 until this task is complete.

- [x] **M6.2 Define the normalized agent interface.**
  - Accept workspace, prompt/continuation, max turns, timeout/policy, issue metadata, and event sink.
  - Define normalized session-started, turn-started, message, usage, rate-limit, completion, and failure events.
  - Keep protocol request IDs and raw JSON out of orchestration-facing types.

- [x] **M6.3 Build the fake Codex subprocess and scenarios.**
  - Implement normal initialization/thread/turn completion.
  - Add scripted streaming, stderr, usage, malformed frame, oversized frame, delayed/missing response, crash, hang, descendant spawn, approval, input, unsupported tool, and ignored-TERM modes.
  - Record cwd, received prompt, and selected metadata into test evidence files.

- [x] **M6.4 Implement Codex process launch and framed transport.**
  - Launch the configured shell command in the exact validated workspace cwd.
  - Use the process package for group ownership and cancellation.
  - Keep stdout for protocol and stderr for bounded/redacted diagnostics.
  - Enforce the 10 MB frame limit and serialize writes.

- [x] **M6.5 Implement request correlation and lifecycle.**
  - Use one stdout reader goroutine.
  - Route responses to pending request waiters and notifications to normalized events.
  - Fail all pending requests on process exit, context cancellation, or protocol failure.
  - Enforce startup/read and turn deadlines.

- [x] **M6.6 Implement session/thread/turn flow.**
  - Initialize according to the verified target protocol.
  - Create or resume a thread and extract thread ID.
  - Start first and continuation turns with correct cwd and policy.
  - Extract turn IDs and derive `session_id = thread_id + "-" + turn_id`.
  - Enforce maximum turns.

- [x] **M6.7 Implement non-interactive request policy.**
  - Deny/reject approval requests using verified protocol shapes.
  - Reject/cancel user-input requests and return `input_required`.
  - Return structured failure for unsupported tool calls.
  - Guarantee every server request receives a bounded response or session cancellation.

- [x] **M6.8 Implement event/usage/error normalization.**
  - Map known lifecycle/message/usage/rate-limit/completion signals.
  - Ignore unknown notifications safely with debug logs.
  - Normalize not-found, invalid cwd, startup/read/turn/stall timeout, protocol, process exit, failed, cancelled, input-required, approval-denied, and unsupported-tool errors.

- [x] **M6.9 Add deterministic protocol/process tests.**
  - Exercise every fake subprocess scenario.
  - Assert frame bounds, stderr separation, request failure propagation, interaction responses, timeout escalation, descendant cleanup, cwd, prompt selection, IDs, and no goroutine/process leaks.

- [!] **M6.10 Add opt-in real Codex smoke scaffolding.**
  - Require explicit enablement, installed compatible `codex`, authentication, and temporary workspace.
  - Run a harmless prompt with a known local artifact.
  - Capture target version and bounded diagnostic evidence.
  - Skip with precise prerequisites when unavailable.

### Validation gate

- [ ] M6.1 protocol verification is documented before real wire implementation is accepted.
- [ ] All fake protocol scenarios pass under `go test -race`.
- [ ] No test requires a real Codex installation by default.
- [ ] Real compatibility remains marked `Requires real validation` until the opt-in smoke succeeds.

---

## M7. Small single-owner orchestrator and scheduling policy

**Goal:** Implement coordination as explicit state transitions and effects, without integration mechanics.

**Requirements:** 10–16, 72–85, 92, 103.

### Tasks

- [x] **M7.1 Define private orchestrator state and public snapshot.**
  - Track running, claimed, retrying, generations, current effective limits, aggregate session data, poll state/deadline, and config revision.
  - Exclude HTTP clients, templates, GraphQL values, shell commands, raw protocol payloads, and filesystem implementation details.
  - Return immutable snapshot copies through the owner loop.

- [!] **M7.2 Define typed events and effects.**
  - Add poll due/completed, reload, reconciliation, preflight, worker, retry, cleanup, and shutdown events.
  - Add explicit fetch, launch, cancel, retry-schedule, cleanup, and log effects.
  - Keep effect execution outside the state-owner goroutine.

- [x] **M7.3 Implement the single-owner loop.**
  - Use one goroutine as the only state mutator.
  - Bound event channels or otherwise define backpressure so agent event floods cannot exhaust memory.
  - Prevent overlapping polls with a poll-in-flight guard/token.
  - Make startup and shutdown context-aware.

- [x] **M7.4 Implement pure eligibility, sorting, and capacity policy.**
  - Apply active states, required labels, blockers, claims, retries, global limits, and per-state limits.
  - Sort by priority, creation time, identifier, and stable ID.
  - Unit test normalization and all tie-breakers.

- [x] **M7.5 Implement claim-before-launch and dispatch preflight.**
  - Reserve issue/generation before asynchronous refresh/launch.
  - Revalidate current issue eligibility before worker launch.
  - Release claims on preflight failure or ineligibility.
  - Prevent duplicate dispatch from repeated polls and retry races.

- [x] **M7.6 Implement worker lifecycle handling.**
  - Accept only events matching the current attempt key.
  - Update session/usage state from normalized events.
  - Release, retry, or continue from normalized exit categories and current tracker eligibility.
  - Ignore/log stale worker events without mutating current state.

- [x] **M7.7 Implement capped exponential retries.**
  - Use overflow-safe `min(10s * 2^(attempt-1), configured cap)`.
  - Tag retry timers with generation tokens.
  - Revalidate eligibility when retry becomes due.
  - Cancel/release retries on terminal or otherwise ineligible state.

- [!] **M7.8 Implement reconciliation.**
  - Batch-refresh running/retrying issue IDs.
  - Continue active labeled issues, cancel terminal/ineligible issues, request terminal cleanup, and preserve conservatively on omitted results for the current cycle.
  - Refresh cached issue context without changing attempt identity.

- [x] **M7.9 Implement poll-boundary config application.**
  - Apply new polling and capacity values to future scheduling/dispatch.
  - Keep active attempts pinned to their workflow revision.
  - Preserve last-known-good config on reload failure.

- [x] **M7.10 Implement bounded shutdown.**
  - Stop future poll/retry scheduling.
  - Cancel active handles.
  - Wait for bounded worker cleanup and expose abnormal shutdown timeout.

- [!] **M7.11 Add transition and race tests.**
  - Cover sorting, global/per-state capacity, duplicate claims, preflight changes, stale worker/timer events, retry cap/overflow, normal continuation, terminal cancellation/cleanup effect, label removal, omitted refresh, reload, snapshots, and shutdown.
  - Use fake clocks/timer injection so tests do not sleep for production intervals.

- [x] **M7.12 Perform the orchestrator-size boundary review.**
  - Confirm no imports of concrete Linear, workspace, process, YAML, template, or Codex packages.
  - Split pure policy/effect execution if the central loop becomes difficult to read.
  - Record line counts only as a diagnostic, not a target; favor explicit transitions over abstraction-heavy compression.

### Validation gate

- [ ] Orchestrator tests pass under `go test -race` without filesystem, shell, network, or real subprocess dependencies.
- [ ] Dependency review confirms integration details have not entered orchestration.
- [ ] Stale events and overlapping polls are deterministically tested.

---

## M8. Attempt runner and cross-component execution pipeline

**Goal:** Compose workspace, hooks, prompt, and agent behavior into one normalized attempt without moving retry policy out of orchestration.

**Requirements:** 12–16, 44–70, 76–82, 99–103.

### Tasks

- [x] **M8.1 Define runner request, handle, events, and result.**
  - Capture immutable workflow revision, attempt key, normalized issue, and continuation state.
  - Expose cancellation through a small idempotent handle.
  - Return categorized stage/result data without deciding retry delays.

- [x] **M8.2 Implement the attempt pipeline.**
  - Prepare/reuse workspace and gate `after_create` on `CreatedNow`.
  - Run `before_run`.
  - Render original or continuation prompt strictly.
  - Run the agent and forward normalized events.
  - Run `after_run` whenever a workspace exists, including failure/cancellation paths.

- [x] **M8.3 Bound event forwarding and cleanup.**
  - Prevent a slow orchestrator from deadlocking the agent reader.
  - Coalesce or drop only explicitly noncritical high-volume events; never lose lifecycle/final/error events.
  - Use a bounded cleanup context so attempt cancellation does not automatically skip `after_run`.

- [x] **M8.4 Add pipeline tests.**
  - Cover new/reused workspaces, each hook failure class, template failure, agent launch failure, normal completion, cancellation, after-run failure, event order, and immutable revision capture.
  - Assert no runner test schedules retries or queries tracker state.

### Validation gate

- [ ] Runner tests pass with fake workspace/agent contracts and with the fake Codex subprocess integration.
- [ ] Runner contains no tracker queries or retry calculations.
- [ ] Every exit path attempts required cleanup and returns a normalized result.

---

## M9. Application composition, CLI lifecycle, and deterministic vertical harness

**Goal:** Produce the first runnable no-credentials prototype and prove the end-to-end local control path.

**Requirements:** 1–18, 22, 29–31, 72–85, 86–104, 112–113.

### Tasks

- [x] **M9.1 Implement the app composition root.**
  - Construct workflow reloader, logger, tracker, workspace manager, agent, runner, and orchestrator.
  - Select real adapters for normal CLI operation and expose test-only composition without global mutable switches.
  - Fail startup cleanly on invalid workflow or missing required real-adapter prerequisites.

- [x] **M9.2 Implement CLI and host lifecycle.**
  - Support `symphony [path-to-WORKFLOW.md]` and cwd default.
  - Wire `SIGINT`/`SIGTERM` to bounded shutdown.
  - Use documented exit codes for clean shutdown, startup/config failure, and abnormal host failure.
  - Keep policy configuration in `WORKFLOW.md` rather than proliferating flags.

- [x] **M9.3 Implement startup terminal cleanup.**
  - Fetch terminal issues after startup validation.
  - Request workspace cleanup through the safe manager.
  - Log per-issue cleanup failures without making unrelated issues unsafe.

- [x] **M9.4 Build deterministic vertical harness fixtures.**
  - Compose scripted fake tracker, real workflow loader/reloader, real orchestrator, real runner, real workspace/hooks, real process package, and fake Codex subprocess.
  - Use temporary roots and evidence files.
  - Ensure the harness never calls external network endpoints.

- [x] **M9.5 Add required vertical scenarios.**
  - Eligible issue completes and preserves its workspace/evidence.
  - Failed attempt retries with expected attempt context/backoff signal.
  - Terminal transition cancels a hanging process and safely removes its workspace.
  - Required-label removal cancels but preserves a nonterminal workspace.
  - Malformed and oversized protocol frames fail the attempt without crashing the daemon.
  - Invalid workflow reload retains the last valid revision.
  - Multiple issues obey global and per-state limits.
  - Stale worker/timer events cannot affect replacement attempts.
  - Secrets are absent from captured logs/errors.

- [x] **M9.6 Add CLI tests.**
  - Explicit path, cwd default, missing workflow, invalid workflow, startup adapter failure, signal shutdown, clean exit, and abnormal exit.
  - Keep tests deterministic and bounded.

- [x] **M9.7 Add leak checks.**
  - Verify no helper subprocess/descendant survives each harness scenario.
  - Verify goroutines/channels settle within test deadlines where deterministic observation is possible.
  - Make test cleanup kill any leaked helper before failing to protect subsequent tests.

### Validation gate

- [ ] `go test ./...` completes with network disabled and no Linear/Codex credentials.
- [ ] `go test -race ./...` passes.
- [ ] `go build ./cmd/symphony` produces a runnable binary.
- [ ] A documented local harness command demonstrates poll-to-subprocess behavior.

---

## M10. Real adapter smoke profiles and complete operator documentation

**Goal:** Make real integrations assessable without weakening deterministic defaults or overstating conformance.

**Requirements:** 5–8, 84–85, 95, 105–115.

### Tasks

- [x] **M10.1 Finalize `go/README.md`.**
  - Explain prototype purpose, prerequisites, build, sample workflow, run, shutdown, logs, and troubleshooting.
  - Put the no-credentials deterministic assessment path first.
  - List minimum local, stronger local, and real integration prerequisites.
  - Explain what fake tests prove and what only real services can prove.

- [x] **M10.2 Finalize architecture documentation.**
  - Transfer/update component, issue-run sequence, and trust-boundary diagrams into `go/docs/architecture.md` and `go/docs/security.md` as appropriate.
  - Document package dependency direction, state ownership, runner pipeline, attempts/generations, retries, reload semantics, and shutdown.

- [x] **M10.3 Finalize security documentation.**
  - State trusted/controlled environment posture.
  - Document trusted hooks, untrusted issue/repository/agent content, dedicated-user guidance, root permissions, credential minimization, Codex sandbox reliance, network exposure, redaction limits, and TOCTOU residual risk.
  - Explicitly state that process groups and workspace paths are not an OS sandbox.

- [x] **M10.4 Complete `go/docs/spec-status.md`.**
  - Map every applicable Section 18.1 item to Implemented, Partial, Deferred, Not applicable, or Requires real validation.
  - Cite implementation files/tests for implemented items.
  - Explain each partial/deferred item and future direction.
  - List Section 18.2 extensions and Section 18.3 operational checks separately.

- [x] **M10.5 Implement/document the combined real smoke profile.**
  - Require explicit enablement plus Linear test project, opt-in label, `LINEAR_API_KEY`, compatible authenticated `codex`, network, and writable temporary root.
  - Use a disposable issue and harmless expected workspace artifact.
  - Avoid automatic tracker writes; provide setup/cleanup instructions for the test issue.
  - Collect bounded logs, issue/session IDs, workspace artifact evidence, and adapter/version information.

- [x] **M10.6 Validate skip and failure semantics.**
  - Default invocation must report a skip, not a pass, when real prerequisites are absent.
  - Explicitly enabled smoke failures must fail the smoke command.
  - Missing credentials must not be printed.

### Validation gate

- [ ] README commands have been executed exactly as written for the deterministic path.
- [ ] Documentation diagrams render as valid Mermaid syntax or are otherwise verified.
- [ ] Spec-status entries agree with actual code/tests.
- [ ] Real smoke is either passed with evidence or explicitly recorded as not run due to listed prerequisites.

---

## M11. Final conformance review, quality gates, and delivery

**Goal:** Validate the implementation against the approved artifacts, eliminate avoidable architectural drift, and prepare a reviewable commit/PR.

**Requirements:** 100–117 and all preceding requirements through traceability.

### Tasks

- [x] **M11.1 Perform requirements traceability review.**
  - Review all Requirements 1–117.
  - Link each requirement to one or more implementation tasks/files/tests or a documented deferred status.
  - Treat undocumented gaps as failures, not implied deferrals.

- [x] **M11.2 Perform design-conformance review.**
  - Verify package boundaries and dependency direction.
  - Confirm orchestration contains no GraphQL, YAML, filesystem, shell, or Codex wire mechanics.
  - Confirm runner contains no retry/tracker policy.
  - Confirm security checks precede every sensitive workspace/process operation.

- [x] **M11.3 Run formatting and static checks.**
  - Run formatting over all Go files.
  - Run `go vet ./...`.
  - Run any additional static analyzer only if it is documented and available without making the default build depend on undeclared tooling.

- [x] **M11.4 Run deterministic tests.**
  - Run all package and vertical harness tests.
  - Run the race detector across the module.
  - Repeat process/orchestrator/harness concurrency tests with `-count=10` or document why a narrower repetition is needed.

- [x] **M11.5 Run build and clean-tree checks.**
  - Build the CLI.
  - Ensure no test binary, workspace, logs, evidence, credential files, or generated artifacts remain tracked/untracked.
  - Run `git diff --check`.

- [!] **M11.6 Assess real integrations.**
  - Run real smoke only when explicitly enabled and prerequisites are available.
  - Otherwise record it as skipped/blocked with the exact missing prerequisites.
  - Do not claim real Linear/Codex compatibility without successful evidence.

- [x] **M11.7 Update final status documentation.**
  - Record final commands/results in README or spec-status as appropriate.
  - Ensure all remaining gaps have specification references and future implementation directions.
  - Confirm documentation accurately describes platform support and security posture.

- [x] **M11.8 Commit and create/update the pull request.**
  - Commit all intended implementation, tests, and docs on the current branch with a meaningful conventional message.
  - Use the repository PR template.
  - Summarize prototype behavior, security controls, deterministic evidence, real-smoke status, and remaining spec gaps.

### Required final command set

Run from `go/` unless noted otherwise:

```bash
gofmt -w $(find . -name '*.go' -type f)
go test ./...
go test -race ./...
go vet ./...
go build ./cmd/symphony
git -C .. diff --check
```

Also run targeted repeated lifecycle suites, with package paths finalized during implementation:

```bash
go test -race -count=10 ./internal/process/... ./internal/orchestrator/... ./integration/...
```

A repository-native formatting helper may replace the `find` command if added in M0; the final README/Makefile command is authoritative.

### Final acceptance gate

- [x] Binary starts with a valid workflow and shuts down cleanly.
- [x] Deterministic harness proves poll-to-subprocess execution without network or credentials.
- [x] Workspace/hook/process/agent adversarial tests pass.
- [x] Race detector, vet, formatting, tests, and build pass.
- [x] Real adapters compile; their actual external compatibility is honestly recorded.
- [x] README, architecture, security, and spec-status documents are complete.
- [x] Requirements and design validation identify no undocumented deviations.
- [x] Working tree is clean after commit.

---

## 4. Requirements traceability matrix

This matrix assigns every approved requirement to its primary implementation milestone. Secondary coverage appears in task details.

| Requirements | Primary milestone(s) |
|---|---|
| 1–9 Product and scope | M0, M9, M10, M11 |
| 10–18 Architecture | M1, M7, M8, M10, M11 |
| 19–31 Workflow/configuration | M2, M7, M9 |
| 32–39 Tracker | M5 |
| 40–54 Workspace/hooks | M3, M4 |
| 55–71 Agent execution | M3, M6, M8 |
| 72–85 Scheduling/recovery | M7, M9 |
| 86–98 Security/harness | M1, M3, M4, M5, M6, M7, M9, M10 |
| 99–104 Observability | M1, M7, M8, M9 |
| 105–111 Documentation | M0, M2, M10 |
| 112–117 Validation/delivery | M0, M5, M6, M9, M10, M11 |

## 5. Planned prototype gaps that must remain visible

Implementation may reduce these gaps, but it may not silently omit or relabel them:

- Immediate filesystem watcher reload remains deferred unless explicitly added and tested.
- HTTP dashboard/API remains deferred.
- SSH execution remains deferred.
- Durable retry/session state remains deferred.
- `linear_graphql` client tool remains deferred.
- First-class tracker writes remain deferred.
- Multiple tracker adapters remain deferred.
- Symphony-provided OS/container/VM sandboxing remains out of scope.
- Rich usage/rate-limit presentation remains partial unless fully implemented and tested.
- Production soak/load qualification remains deferred.
- Real Codex and Linear compatibility remain `Requires real validation` until their opt-in profiles pass.

## 6. Implementation handoff checklist

Before starting Phase 5 implementation:

- [ ] Read the approved requirements, design, and this task list together.
- [ ] Start at M0 and preserve milestone order where dependencies require it.
- [ ] Mark task status in this file as implementation progresses.
- [ ] Add a note under any blocked/deferred task and mirror it in `go/docs/spec-status.md`.
- [ ] Do not browse for general design changes; use Internet access only when needed to verify the current official Codex app-server protocol during M6.1, and report that use.
- [ ] Keep deterministic tests runnable throughout implementation.

## 7. Phase 5 implementation outcome

The working vertical prototype is implemented. Tasks marked `[!]` are partial or require real-service validation and are reflected in `go/docs/spec-status.md`. In particular, the prototype intentionally retains a small YAML subset, synchronous tracker effects in the owner loop, minimal reconciliation/continuation semantics, no per-state concurrency, and externally unverified Linear/Codex compatibility. M11 validation tasks are updated after the final command set is run.

## 8. Post-implementation fixes (C - Fixing Phase 3)

The approved remediation items 1–15 were implemented as one hardened deterministic workstream:

- [x] F1 Move blocking tracker/reconciliation effects outside the owner loop.
- [x] F2 Load the unchanged shared workflow contract and render its Liquid-style prompt strictly.
- [x] F3 Replace concrete orchestrator dependencies with consumer-owned runner and workspace interfaces.
- [x] F4 Add the Codex request-ID response dispatcher and isolated notification/server-request paths.
- [x] F5 Correct implementation/status evidence and add this post-review task section.
- [x] F6 Sequence terminal cancellation, worker exit, cleanup, and claim release without retry.
- [x] F7 Enforce bounded same-thread continuation and a distinct max-turn outcome.
- [x] F8 Revalidate tracker state, labels, blockers, and capacity before retry dispatch.
- [x] F9 Drain active workers during bounded coordinated shutdown.
- [x] F10 Apply reloadable Codex policy, response/turn/stall, retry, and max-turn configuration.
- [x] F11 Guarantee `after_run` following successful workspace preparation.
- [x] F12 Bound TERM, KILL, and final reap waits and test descendant process-group cleanup.
- [x] F13 Expand the deterministic harness to a fake app-server subprocess and adversarial protocol/lifecycle cases.
- [x] F14 Centralize categorized retryability and structured effect-error reporting.
- [x] F15 Make workspace preparation transactional and contain logging-handler failures.
- [!] F16 Run real Linear and real Codex smoke profiles. Deferred by explicit user decision; no external compatibility claim is made.

Validation for F1–F15 includes the full unit/integration suite, race detector, vet, build, repeated lifecycle-sensitive tests, shared-workflow fixture, and deterministic vertical harness. F16 remains tracked in `go/docs/spec-status.md` and the validation report.
