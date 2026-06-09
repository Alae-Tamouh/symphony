# Validation Report: Go Symphony Prototype

**Feature:** Go Symphony vertical prototype
**Review target:** Commit `80d5f02` (`Add Go Symphony prototype: implementation, docs, and deterministic test harness`)
**Requirements:** [`REQUIREMENTS-go-symphony-prototype.md`](REQUIREMENTS-go-symphony-prototype.md)
**Design:** [`DESIGN-go-symphony-prototype.md`](DESIGN-go-symphony-prototype.md)
**Task list:** [`TASKLIST-go-symphony-prototype.md`](TASKLIST-go-symphony-prototype.md)
**Status:** RESOLVED FOR APPROVED DETERMINISTIC SCOPE — REAL ADAPTER VALIDATION DEFERRED

## Summary verdict

**Original verdict (before remediation): Not ready to be assessed as the approved working prototype.**

The implementation establishes useful package boundaries and compiles into a small Go service, but static inspection found critical scheduling/cancellation defects, incompatibility with the repository's shared `WORKFLOW.md` contract, missing max-turn/continuation behavior, incomplete process cleanup guarantees, and a deterministic harness far narrower than the requirements and task list claim. The repository documentation does disclose some prototype gaps, but several findings below are correctness or safety defects rather than acceptable documented deferrals.

## Original Maintainability and Architectural Drift Remarks (pre-remediation)

1. **[P0] Blocking tracker and workspace I/O runs inside the single state-owner loop.** This violates the design's explicit effect boundary and makes cancellation, worker events, snapshots, and shutdown wait behind network/filesystem calls.
2. **[P1] The workflow loader uses a custom partial YAML parser and Go-template syntax instead of the shared repository contract.** This creates a second workflow dialect and makes the Go implementation incompatible with the existing `WORKFLOW.md`.
3. **[P1] The concrete orchestrator depends directly on `*runner.Runner` and `*workspace.Manager`.** This narrows testability and contradicts the design's consumer-owned runner/workspace contracts.
4. **[P1] The Codex transport has no pending-request dispatcher.** Each synchronous `call` reads from a shared message channel and can consume/drop unrelated notifications or responses, making extension and concurrency fragile.
5. **[P1] The task list overstates implementation completion.** Numerous required adversarial tests and lifecycle behaviors are marked complete despite not appearing in code or tests.

## Original Functional Issues and Errors (pre-remediation)

1. **[P0] Terminal reconciliation can turn a cancellation into a retry and reuse a workspace while it is being deleted.**
2. **[P0] The Go implementation cannot consume the repository's actual shared `WORKFLOW.md` prompt/config contract.**
3. **[P0] `agent.max_turns` is not enforced and normal completion never performs continuation turns.**
4. **[P1] The orchestrator returns before active workers and process groups are confirmed stopped.**
5. **[P1] Stale retry events can dispatch issues that became terminal or lost required labels.**
6. **[P1] Max-turn and retry configuration reload validation is incomplete; stall timeout is configured but unused.**
7. **[P1] `after_run` is skipped when `before_run` or prompt rendering fails, contrary to the hook lifecycle contract.**
8. **[P1] Hook/Codex process cleanup can block forever after `SIGKILL` because the final wait has no bound.**
9. **[P1] The deterministic harness does not exercise a subprocess, hooks, retries, reconciliation, malformed protocol, cancellation, or secret redaction.**
10. **[P2] Startup cleanup failures and terminal fetch failures are silently ignored.**

---

## Phase 1 — Implementation Checkup

Tests were not run during this phase, per the review procedure.

### Prioritized static findings

#### 1. [P0 — Critical] Terminal reconciliation races workspace deletion with an automatically scheduled retry

**Evidence**

- Terminal reconciliation calls `r.cancel()` and launches `Workspace.Remove` asynchronously, but it does not mark the attempt terminal, clear its claim/retry state, or attach a no-retry outcome.
- The cancelled runner returns an error; `finish` treats every non-nil error as retryable and schedules a retry using the stale issue snapshot.
- The retry event dispatches the issue directly without a tracker preflight.

**Impact**

A terminal issue can be relaunched after cancellation. Worse, the retry may reuse/create the same workspace while asynchronous terminal cleanup is deleting it. This breaks issue-state safety, workspace isolation expectations, and the core requirement that terminal issues stop and release work.

**Requirements/design deviations**

- Requirements 78–82 and task M7.8 require terminal runs and retries to be cancelled/released and terminal workspaces safely cleaned.
- The design requires tracker eligibility to gate retry dispatch and generation-tagged effects to prevent stale actions.

**Recommendation**

Represent cancellation reason/state in the running entry. On terminal reconciliation, atomically mark the generation non-retryable, remove pending retry metadata, cancel the worker, wait for its exit, and sequence cleanup after worker completion. Retry timers must perform a fresh tracker eligibility lookup before dispatch.

#### 2. [P0 — Critical] The workflow implementation is incompatible with the shared repository `WORKFLOW.md`

**Evidence**

- The repository workflow uses Liquid-style lowercase fields and control flow such as `{{ issue.identifier }}` and `{% if attempt %}`.
- The Go example and renderer use Go templates with exported field syntax such as `{{.Issue.Identifier}}`.
- The custom parser implements only a small hand-written YAML subset and silently ignores unsupported known fields, including Codex policy values required by the repository workflow.

**Impact**

The approved requirement that core workflow files be usable by both implementations is not met. Pointing the Go binary at the repository's real `elixir/WORKFLOW.md` will fail prompt parsing/rendering or apply different runtime policy. Silent omission of policy fields is especially risky because operators may believe configured sandbox/approval values are honored.

**Requirements/design deviations**

- Requirements 19–21 require the core `WORKFLOW.md` schema and cross-implementation compatibility.
- `SPEC.md` requires strict Liquid-compatible semantics and pass-through Codex policy settings.

**Recommendation**

Use a maintained YAML parser and a Liquid-compatible strict template engine, or implement a fully tested compatibility layer for the exact shared syntax. Parse and pass through `approval_policy`, `thread_sandbox`, and `turn_sandbox_policy`; reject unsupported known fields instead of silently ignoring them.

#### 3. [P0 — Critical] Maximum turns and continuation behavior are not implemented

**Evidence**

- `agent.Request.MaxTurns` is populated but never read by the Codex client.
- The client starts exactly one turn and returns after the first `turn/completed` notification.
- The orchestrator marks every successful result as completed and never schedules the specification's continuation retry after normal exit.
- The runner only selects continuation guidance if a nonempty thread ID was supplied, but no normal-success path supplies that thread for another attempt.

**Impact**

The service cannot perform the required repeated-turn workflow. Active issues stop after a single turn even if they remain eligible, and `max_turns` provides no safety bound.

**Requirements/design deviations**

- Requirements 64–65 and 80–81 require continuation semantics and max-turn enforcement.
- Task M6.6 and M7.6 are marked complete despite the behavior being absent.

**Recommendation**

Implement an explicit in-worker turn loop capped by `MaxTurns`, or schedule normal-completion continuation through the orchestrator while preserving the thread ID and incrementing turn count. Revalidate tracker eligibility before each continuation and add tests for first prompt vs continuation prompt, cap enforcement, and normal-completion retry.

#### 4. [P0 — Critical] Retry timers do not revalidate tracker eligibility

**Evidence**

- `retryEvent` stores the old normalized issue and directly calls `dispatch` when the timer fires.
- The retry path checks only claim/retry generation maps; it does not call `IssuesByID` or reapply active-state/required-label rules.

**Impact**

Issues that become terminal, leave active states, or lose required labels between failure and retry are relaunched. This is a direct violation of the scheduler's dispatch gating and recovery contract.

**Recommendation**

Make retry-due an effect that fetches the current issue by stable ID, then dispatch only if current state/labels are eligible and capacity remains. Otherwise clear retry/claim state and trigger terminal cleanup when appropriate.

#### 5. [P1 — High] Shutdown returns before workers and descendants are confirmed stopped

**Evidence**

- On host context cancellation, the orchestrator cancels running contexts and immediately returns.
- There is no bounded wait for runner results, `after_run`, process-group termination, or retry-timer suppression.

**Impact**

The CLI can report a clean shutdown while hooks/Codex cleanup is still running. Goroutines may block sending events to an event loop that has exited, and child processes may outlive the service briefly or indefinitely if lower-level cleanup stalls.

**Requirements/design deviations**

- Requirements 54, 69, 85 and task M7.10 require bounded coordinated shutdown.

**Recommendation**

Enter a shutdown state, stop polls/retries, cancel workers, drain matching completion events until all attempts finish or a host grace deadline expires, and report abnormal timeout if cleanup cannot complete.

#### 6. [P1 — High] Blocking integration I/O executes inside the orchestrator owner loop

**Evidence**

- `tick` performs workflow file I/O, tracker reconciliation calls, candidate polling, and per-candidate preflight calls synchronously.
- Startup terminal fetch and workspace removal also execute synchronously in `Run`.

**Impact**

A slow or hung tracker call prevents the owner loop from handling cancellation, agent events, snapshots, retries, and shutdown. Although HTTP requests have a client timeout, they can still block the state owner for long periods and violate the approved architecture.

**Requirements/design deviations**

- Requirement 13 and design Section 6 require slow I/O to run outside the owner loop and return immutable result events.

**Recommendation**

Convert workflow reload, tracker fetches, and cleanup into explicit asynchronous effects with tokens/generations. Keep only transition application in the owner loop.

#### 7. [P1 — High] `after_run` is not guaranteed once a workspace exists

**Evidence**

- The runner returns immediately when `before_run` fails.
- It also returns immediately when prompt rendering fails.
- `after_run` is called only after `Agent.Run` returns.

**Impact**

Repository cleanup/telemetry hooks do not run for two required failure classes, contradicting the specification's “success, failure, timeout, or cancellation once workspace exists” rule.

**Recommendation**

After successful workspace preparation, install a deferred bounded `after_run` invocation. Preserve the primary error and log/attach the nonfatal `after_run` failure separately.

#### 8. [P1 — High] Process termination can block forever after forced kill

**Evidence**

- After the grace timer expires, `WaitContext` sends `SIGKILL` and performs an unbounded `<-done`.
- If a platform/process edge case prevents `Wait` from returning, the caller never regains control.

**Impact**

A malicious or pathological subprocess can permanently stall hook execution, an agent attempt, or service shutdown despite the advertised bounded lifecycle.

**Recommendation**

Add a second bounded reap deadline after `SIGKILL`. Return a distinct unreaped-process error if it expires, retain PID evidence for operators, and add descendant/ignored-TERM tests.

#### 9. [P1 — High] Codex request handling is not safe for interleaved protocol traffic

**Evidence**

- Each `call` directly reads the shared `messages` channel until its response ID appears.
- Notifications read during a synchronous call are not forwarded to the session event loop.
- A response for a different request ID is effectively discarded unless it is also a server request with a method.

**Impact**

Notifications emitted during initialization/thread/turn startup can be lost. Future concurrent requests cannot be supported reliably, and request/response ordering assumptions are much stronger than the protocol contract.

**Recommendation**

Use one reader dispatcher with a pending-request map keyed by ID and a separate notification/server-request stream. Fail all pending requests on EOF/cancellation. Add interleaving and out-of-order response tests.

#### 10. [P1 — High] Codex policy and timeout configuration are incomplete or hard-coded

**Evidence**

- The workflow config model does not contain `approval_policy`, `thread_sandbox`, or `turn_sandbox_policy`.
- `turn/start` hard-codes approval `never`, workspace-write sandbox, and network disabled.
- `stall_timeout_ms` is parsed but never enforced.
- Default `read_timeout_ms` is 30 seconds rather than the specification's 5 seconds.

**Impact**

Operators cannot select the documented policy posture, existing workflows are silently misapplied, network-requiring workflows fail unexpectedly, and stalled sessions are not detected as configured.

**Recommendation**

Model/pass through the policy fields supported by the verified Codex schema, align defaults, enforce stall detection based on last event activity, and test reload/application semantics.

#### 11. [P1 — High] The deterministic harness does not validate the claimed vertical/security behavior

**Evidence**

- The integration harness uses an in-memory fake agent, not the fake Codex subprocess or real transport/process package.
- It waits for a 100ms context timeout and only checks for the ownership marker.
- It does not assert prompt/cwd evidence, completion, retries, cancellation, hooks, malformed/oversized frames, stale events, concurrency, or redaction.
- Process, workspace, orchestrator, and Codex tests each contain only one or two happy/basic cases.

**Impact**

The default green suite does not provide evidence for the feature's central goal: a hardened scheduler-to-subprocess vertical prototype. The task list marks many adversarial scenarios complete without corresponding tests.

**Recommendation**

Build the scripted fake Codex subprocess described by the design and implement the nine required harness scenarios plus process-descendant, hook-failure, secret-redaction, stale-event, and shutdown cases. Update task statuses to match actual evidence.

#### 12. [P1 — High] Retry policy retries all failures indiscriminately

**Evidence**

- `finish` schedules a retry for every non-nil runner error.
- There is no classification for nonretryable configuration/template/input-required/approval-denied/unsafe-workspace failures.

**Impact**

Permanent and security-significant failures loop forever, repeatedly executing hooks and agent startup attempts.

**Recommendation**

Define retryability centrally by stable error category. Block or release nonretryable attempts with operator-visible state, and retry only transient tracker/process/transport classes under current eligibility.

#### 13. [P2 — Medium] Startup cleanup and reconciliation errors are under-reported

**Evidence**

- Startup `TerminalIssues` failure is ignored.
- Every startup workspace removal error is ignored.
- Reconciliation lookup errors and missing results are ignored without operator-visible diagnostics.

**Impact**

Operators cannot tell that terminal workspaces remain or that active state was not reconciled. This weakens restart recovery and observability.

**Recommendation**

Emit categorized structured events with issue context, distinguish partial cleanup failures, and define conservative behavior for missing issue IDs.

#### 14. [P2 — Medium] Workspace creation leaves partial state after `after_create` failure

**Evidence**

- `Prepare` creates the directory and ownership marker, runs `after_create`, and returns the error without removing the newly-created partial workspace.

**Impact**

A later attempt treats the failed workspace as reusable and skips `after_create`, potentially running against incomplete repository contents.

**Recommendation**

On fatal `after_create` failure for `CreatedNow`, remove the workspace safely or write a preparation-state marker that forces re-preparation before reuse.

#### 15. [P2 — Medium] Logging-failure safety is not implemented as required

**Evidence**

- The logger facade directly calls `slog.Logger.Log` with no panic recovery or handler error strategy.
- The test only checks redaction/tail buffering; it does not exercise a failing/panicking handler.

**Impact**

A custom logging handler panic can crash orchestration, contrary to Requirements 101 and task M1.4/M1.6.

**Recommendation**

Wrap handler calls with a narrowly scoped recovery/fallback path, or document the standard handler trust assumption and amend the requirement. Add a deliberately failing handler test.

### Positive observations

- Package separation is generally understandable, and the orchestrator is much smaller than the Elixir reference.
- Stable issue IDs are used for internal map keys while identifiers are used for workspaces/logs.
- Workspace ownership markers are a useful collision defense.
- Protocol stdout and diagnostic stderr are separated.
- The real smoke profile is explicitly opt-in rather than silently reported as a pass.
- Security documentation correctly states that workspace/process controls are not an OS sandbox.

---

## Phase 2 — Local Tests

### Commands executed

1. `rg -n '^func Test' go | sort`
2. `cd go && go test ./...`
3. `cd go && go test -race ./...`
4. `cd go && go vet ./...`
5. `cd go && go build -o /tmp/symphony-review-build/symphony ./cmd/symphony`
6. `cd go && go test -race -count=10 ./internal/process ./internal/orchestrator ./integration`
7. `cd go && go test -v ./integration -run TestRealSmoke`

### Results

- Commands 2–6 passed.
- The real smoke test command passed with `TestRealSmoke` explicitly **skipped** because `SYMPHONY_REAL_SMOKE=1` and `SYMPHONY_REAL_WORKFLOW` were not supplied.
- The test inventory contains only 18 test functions across the entire Go implementation.

### Prioritized test findings

#### 1. [P0] Green tests do not cover the critical terminal-cancel/retry race

No test starts a running attempt, changes its issue to a terminal state, verifies cancellation, waits for worker exit, asserts no retry is scheduled, and proves cleanup occurs only after the worker stops. The highest-risk static defect therefore remains completely untested despite all suites passing.

**Recommendation:** Add a deterministic orchestrator/vertical test with a controllable hanging agent and workspace sentinel. Assert event ordering: terminal refresh → cancel → worker exit → cleanup, with no retry timer and no replacement dispatch.

#### 2. [P0] The shared repository workflow is not used as a compatibility fixture

Workflow tests use Go-template syntax and custom front matter. No test loads `elixir/WORKFLOW.md` or an equivalent Liquid-style fixture. The suite therefore cannot detect the cross-implementation compatibility failure.

**Recommendation:** Add a compatibility test that loads the repository workflow unchanged, validates all known core fields, and renders its prompt for first and retry attempts.

#### 3. [P0] Max-turn and normal-continuation behavior have no tests

The Codex test covers exactly one initialization, thread start, turn start, and successful completion. It does not test additional turns, continuation prompts, max-turn exhaustion, thread reuse, or normal completion while the issue remains active.

**Recommendation:** Add protocol and runner/orchestrator tests for multi-turn sessions, thread reuse, first-vs-continuation input, max-turn cap, and eligibility checks between continuations.

#### 4. [P1] Process tests do not validate descendant cleanup or forced-kill bounds

The process suite tests a successful shell and one `sleep` timeout. It does not spawn descendants, ignore `SIGTERM`, verify `SIGKILL`, assert descendant death, test stdout/stderr flood bounds, or exercise the unbounded post-kill wait.

**Recommendation:** Add helper-process scenarios with PID evidence, ignored TERM, descendants, inherited pipes, output flood, concurrent exit/cancel, and a bounded unreaped-process outcome.

#### 5. [P1] Workspace/hook tests omit most required adversarial cases

Only ordinary create/remove and one direct workspace symlink are tested. Missing cases include root equality, sibling-prefix confusion, symlinked root components, ownership collision, repeated cleanup, partial `after_create` failure, `before_run`/`after_run` semantics, timeout, descendants, metacharacter environment values, redaction, and outside-root sentinels.

**Recommendation:** Implement the workspace/hook matrix from Requirements 89–90 and task M4.6/M4.7 before treating the safety workstream as complete.

#### 6. [P1] Codex protocol tests omit malformed/interleaved/interactive behavior

The single shell fixture always returns responses in strict request order. There are no tests for malformed or oversized frames, response timeout, turn timeout, EOF/crash, notifications before responses, out-of-order IDs, approval requests, user input, unsupported tools, stderr floods, or descendant cleanup.

**Recommendation:** Replace the single script with the designed scenario-driven fake Codex subprocess and cover every required protocol/process failure mode.

#### 7. [P1] Orchestrator tests cover only sorting and one backoff value

No test executes the owner loop or verifies global/per-state capacity, duplicate claims, preflight state changes, reconciliation, stale events, retries, snapshots, reloads, or shutdown. `-race -count=10` passing on this package provides little confidence because the concurrency-sensitive paths are not exercised.

**Recommendation:** Add fake clock/effect-driven transition tests and full loop tests before relying on the race result.

#### 8. [P1] The vertical harness does not prove poll-to-subprocess execution

It injects an in-memory fake agent and only checks workspace marker creation after a timeout. The process package and Codex transport are bypassed, so the claimed deterministic vertical profile is not actually tested.

**Recommendation:** Run a real local fake app-server subprocess, assert its cwd and prompt evidence, and verify completion/cancellation/process cleanup.

#### 9. [P2] Real integration remains blocked, not passed

The opt-in smoke profile correctly skips, but no evidence exists for actual Linear auth/query compatibility or the targeted installed Codex app-server protocol.

**Blocked by:** no enabled disposable Linear workflow, no supplied `LINEAR_API_KEY`, and no explicitly enabled authenticated Codex smoke configuration.

**Recommendation:** Keep `Requires real validation` status and do not promote the prototype as externally validated until the smoke profile runs successfully.

---

## Phase 3 — Application Validation Plan

The prototype is a CLI daemon, not a browser application. Browser routes and agent-browser are not applicable. Validation uses the compiled CLI, local fixture processes, filesystem evidence, structured stderr logs, and optional real Linear/Codex resources.

### Scenario 1 — CLI startup and graceful shutdown with fake tracker

- **User goal:** Confirm an operator can start the daemon from a valid workflow and terminate it cleanly.
- **Route/page:** CLI process; no browser route.
- **Exact steps:**
  1. Create a temporary `WORKFLOW.md` with `tracker.kind: fake`, a short poll interval, and a temporary workspace root.
  2. Run the compiled `symphony` binary with that explicit workflow path.
  3. Wait for the `service_started` structured log.
  4. Send `SIGTERM`.
  5. Capture exit code and stderr JSON logs.
- **Expected result:** Startup succeeds, polling remains idle, shutdown emits `service_stopped`, and exit code is 0.
- **Evidence:** Workflow fixture, stderr log, process exit code, workspace-root listing.
- **Pass/fail:** Pass only if the process exits within a bounded time with code 0 and no child process remains.

### Scenario 2 — Explicit and default workflow path validation

- **User goal:** Confirm CLI path precedence and clear startup failures.
- **Route/page:** CLI process.
- **Exact steps:**
  1. Run with an explicit missing file.
  2. Run from an empty directory without an argument.
  3. Run from a directory containing a valid `WORKFLOW.md` without an argument and terminate after startup.
- **Expected result:** Missing explicit/default files exit nonzero with categorized workflow errors; cwd default starts successfully.
- **Evidence:** Commands, exit codes, stderr.
- **Pass/fail:** Pass if all three path-selection outcomes match the specification.

### Scenario 3 — Shared repository workflow compatibility

- **User goal:** Confirm one repository workflow can be used by both the Elixir and Go implementations.
- **Route/page:** CLI/config load.
- **Exact steps:**
  1. Set a dummy nonempty `LINEAR_API_KEY` only to pass secret presence validation.
  2. Start the Go binary with `elixir/WORKFLOW.md`.
  3. Capture whether startup parsing and prompt compilation succeed before any real tracker call is required.
- **Expected result:** The workflow loads, all core fields are represented, and Liquid prompt syntax is accepted.
- **Evidence:** Exit status and stderr parsing/template errors.
- **Pass/fail:** Fail on parser/template incompatibility or silently ignored core policy fields.

### Scenario 4 — Local fake Codex subprocess vertical run

- **User goal:** Prove poll-to-workspace-to-subprocess-to-completion behavior without credentials.
- **Route/page:** Local harness process.
- **Exact steps:**
  1. Start a scripted fake tracker with one eligible issue.
  2. Configure a fake JSONL app-server executable that records cwd, prompt, thread/turn requests, and termination.
  3. Run the real workflow loader, orchestrator, runner, workspace manager, process manager, and Codex adapter.
  4. Wait for successful completion.
- **Expected result:** Exactly one issue dispatches, app-server cwd equals the issue workspace, prompt contains issue data, session IDs are recorded, and no process remains.
- **Evidence:** Structured logs, fake-server transcript, cwd/prompt evidence files, process-liveness check, workspace tree.
- **Pass/fail:** Pass only if every real local boundary is exercised; an in-memory agent does not satisfy this scenario.

### Scenario 5 — Terminal transition cancellation and cleanup sequencing

- **User goal:** Ensure terminal tracker state stops an active run safely and never retries it.
- **Route/page:** Local harness process.
- **Exact steps:**
  1. Dispatch an issue to a fake app-server that hangs and writes its PID/workspace sentinel.
  2. Change the scripted tracker state to `Done`.
  3. Trigger reconciliation.
  4. Observe cancellation, worker exit, cleanup, and scheduler state for longer than the first retry delay.
- **Expected result:** Process group terminates; retry count remains zero; no replacement process launches; cleanup occurs after worker exit; workspace is removed safely.
- **Evidence:** Timestamped event log, PIDs, process-liveness checks, retry/dispatch counts, workspace existence over time.
- **Pass/fail:** Fail on any retry, concurrent delete/reuse, surviving process, or cleanup before worker exit.

### Scenario 6 — Required-label removal cancellation without cleanup

- **User goal:** Confirm a nonterminal issue that loses eligibility is stopped but its workspace is preserved.
- **Route/page:** Local harness process.
- **Exact steps:** Dispatch a hanging issue with the required label, remove the label in the fake tracker, reconcile, and observe state/process/workspace.
- **Expected result:** Process stops, claim/retry state clears, no retry occurs, and workspace remains.
- **Evidence:** Tracker snapshots, scheduler snapshot, PID liveness, workspace tree.
- **Pass/fail:** Pass only if cancellation and preservation both occur.

### Scenario 7 — Hook lifecycle and secret handling

- **User goal:** Validate hook semantics and prevent secret disclosure.
- **Route/page:** Local filesystem/process harness.
- **Exact steps:**
  1. Configure hooks that record order and issue environment values.
  2. Run success, `before_run` failure, prompt failure, agent failure, timeout, and cancellation variants.
  3. Include a registered secret in hook stderr.
- **Expected result:** `after_create` runs once; `before_run` runs each attempt; `after_run` runs whenever a workspace exists; nonfatal hooks do not replace the primary result; timeout kills descendants; logs/errors redact the secret.
- **Evidence:** Hook-order file, child PID checks, captured logs/errors.
- **Pass/fail:** Fail if lifecycle order differs, descendants survive, or the secret appears.

### Scenario 8 — Malformed, oversized, interleaved, and interactive Codex protocol

- **User goal:** Confirm the agent boundary fails safely under hostile or unexpected protocol traffic.
- **Route/page:** Fake app-server subprocess.
- **Exact steps:** Run separate scripted scenarios for malformed JSON, >10MB frame, response timeout, notification-before-response, out-of-order response IDs, process crash, approval request, user-input request, unsupported tool call, and ignored termination.
- **Expected result:** Each scenario returns the documented normalized error, never deadlocks, answers server requests fail-closed, preserves stderr separation, and reaps all descendants.
- **Evidence:** Result categories, protocol transcript, bounded diagnostics, PIDs, elapsed time.
- **Pass/fail:** Pass only if every scenario terminates within its deadline and leaves no process/goroutine leak.

### Scenario 9 — Multi-turn continuation and max-turn cap

- **User goal:** Confirm active work continues on one thread without exceeding configured turns.
- **Route/page:** Fake app-server plus scripted tracker.
- **Exact steps:** Configure `max_turns: 3`; have the app-server complete three turns while the issue remains active; capture turn inputs and IDs.
- **Expected result:** First turn gets the rendered issue prompt; later turns get continuation guidance; the same thread is reused; no fourth turn starts; final scheduler behavior is documented and eligibility-aware.
- **Evidence:** Protocol transcript, thread/turn IDs, prompts, scheduler state.
- **Pass/fail:** Fail if only one turn occurs, the original prompt is resent, or the cap is exceeded.

### Scenario 10 — Invalid workflow reload retains last-known-good behavior

- **User goal:** Update policy without crashing or mutating active attempts.
- **Route/page:** CLI daemon plus workflow file.
- **Exact steps:** Start with a valid short interval, begin an attempt, replace the file with invalid front matter, then restore a valid file with a different interval/concurrency setting.
- **Expected result:** Invalid revision logs an error and preserves current effective settings; active attempt keeps its original revision; restored valid settings apply to future scheduling.
- **Evidence:** Workflow hashes, logs, poll timestamps, attempt revision IDs.
- **Pass/fail:** Pass if no invalid config is applied and the restored revision takes effect prospectively.

### Scenario 11 — Real Linear read-only smoke

- **User goal:** Validate authentication, project filtering, pagination, normalization, and terminal queries against Linear.
- **Route/page:** Linear GraphQL API through the CLI/smoke test.
- **Exact steps:** Supply a disposable project, opt-in label, `LINEAR_API_KEY`, and isolated workspace; enable the real smoke profile.
- **Expected result:** Only intended issues are fetched; no tracker writes occur; API credentials do not appear in logs.
- **Evidence:** Redacted HTTP/log evidence, issue IDs, test-project screenshots or API snapshots if available.
- **Pass/fail:** Pass only with successful real responses and correct filtering.

### Scenario 12 — Real Codex app-server smoke

- **User goal:** Validate exact installed-version protocol compatibility and harmless workspace execution.
- **Route/page:** Installed authenticated `codex app-server`.
- **Exact steps:** Generate/record the installed schema/version, run a harmless prompt in a temporary workspace, and verify a known artifact plus clean process exit.
- **Expected result:** Initialize/thread/turn flow succeeds with configured policy; session IDs and completion are observed; artifact is created only inside the workspace.
- **Evidence:** Codex version/schema metadata, redacted protocol events, artifact, workspace tree, process exit.
- **Pass/fail:** Pass only if actual installed Codex completes the turn and no external path is modified.

---

## Phase 4 — Application Validation Execution

Evidence was collected under `/tmp/symphony-review-evidence`. No repository implementation files were modified.

### 1. Scenario 1 — CLI startup and graceful shutdown: **PASS (idle case only)**

- Built binary: `/tmp/symphony-review-build/symphony`.
- Started with an explicit fake-tracker workflow.
- Sent `SIGTERM` after startup.
- Exit code: `0`.
- Structured stderr contained `service_started` and `service_stopped`.
- No issue was running, so this result does **not** validate active worker/process shutdown.

**Evidence:** `s1.err`, `s1.out`.

### 2. Scenario 2 — Workflow path selection: **PASS**

- Explicit missing path exited `1` with a categorized workflow read error.
- Default `./WORKFLOW.md` from an empty directory exited `1`.
- Default valid `./WORKFLOW.md` started and stopped with exit code `0`.

**Evidence:** `s2-exp.err`, `s2-defmiss.err`, `s2-def.err`.

### 3. Scenario 3 — Shared repository workflow compatibility: **FAIL**

First execution used `elixir/WORKFLOW.md` with `LINEAR_API_KEY=dummy`. Startup failed before polling:

```text
workflow: tracker: project_slug and api_key are required
```

The workflow intentionally relies on the specification's canonical `LINEAR_API_KEY` fallback and does not include an `api_key` field. The Go loader resolves environment variables only when the field explicitly contains `$VAR`; it does not apply the canonical fallback.

A temporary copy with `api_key: $LINEAR_API_KEY` inserted did start, proving the first failure was configuration compatibility rather than file access. It then attempted a real Linear request and received a network/environment `Forbidden` transport response. Prompt Liquid compatibility could not be reached without dispatching an issue, but static inspection already confirms the renderer uses incompatible Go-template syntax.

**Evidence:** `s3.err`, `s3b.err`, `shared-with-key.md`.

**Actionable recommendation:** Implement canonical `LINEAR_API_KEY` fallback and shared Liquid prompt syntax, then add the unchanged repository workflow as a fixture.

### 4. Scenario 4 — Local fake Codex subprocess vertical run: **FAIL (existing harness is insufficient)**

`go test -v ./integration -run TestVerticalHarness` passed, but the test injects an in-memory fake agent. It did not launch a subprocess, exercise Codex JSONL transport, capture cwd/prompt evidence, or verify process cleanup. Therefore it does not meet this scenario's pass criteria.

**Evidence:** `s4.txt` plus source inspection of `go/integration/harness_test.go`.

### 5. Scenario 5 — Terminal transition cancellation and cleanup sequencing: **BLOCKED BY MISSING HARNESS CONTROL / STATIC FAILING DESIGN**

The current fake tracker can mutate issue snapshots, but the orchestrator exposes no deterministic tick/fake-clock control and the integration harness lacks a hanging subprocess plus event evidence. Static inspection predicts cancellation will schedule a retry and race cleanup, so executing this safely requires the missing scenario harness.

**Needed to execute:** controllable hanging fake agent process, deterministic reconciliation trigger, scheduler snapshot/event log, and shortened retry clock.

### 6. Scenario 6 — Required-label removal cancellation without cleanup: **BLOCKED**

**Missing:** controllable long-running attempt, deterministic reconciliation trigger, and scheduler state evidence.

### 7. Scenario 7 — Hook lifecycle and secret handling: **BLOCKED / PARTIAL STATIC FAILURE**

No fixture exists for hook ordering, descendant PIDs, or captured redacted logs. Static inspection shows `after_run` is skipped after `before_run` and prompt failures, so the scenario would fail those variants.

### 8. Scenario 8 — Adversarial Codex protocol: **BLOCKED**

The only fake protocol fixture supports a single ordered success flow. There are no selectable malformed, oversized, interleaved, interactive, crash, or ignored-termination scenarios.

### 9. Scenario 9 — Multi-turn continuation and max-turn cap: **FAIL BY INSPECTION / NOT EXECUTABLE**

The client returns after the first `turn/completed` and never reads `MaxTurns`. No harness can produce the expected three-turn transcript because the implementation lacks the behavior.

### 10. Scenario 10 — Invalid reload retains last-known-good: **PARTIAL PASS**

`go test -v ./internal/workflow -run TestReloaderLastGood` passed and proves the loader returns the previous revision after invalid content. It does not prove active-attempt revision pinning or future poll interval/concurrency application.

**Evidence:** `s10.txt`.

### 11. Scenario 11 — Real Linear read-only smoke: **BLOCKED**

**Missing prerequisites:** explicitly enabled disposable test workflow/project, valid `LINEAR_API_KEY`, intended opt-in issue/label, and permitted outbound Linear access. The temporary dummy request returned `Forbidden` and is not a valid integration result.

### 12. Scenario 12 — Real Codex app-server smoke: **BLOCKED**

**Missing prerequisites:** installed compatible `codex` binary, authenticated session, generated schema/version evidence, explicit smoke enablement, and harmless disposable workspace workflow.

### Execution summary

- **Passed:** 2 scenarios (idle startup/shutdown; path selection).
- **Partially passed:** 1 scenario (last-known-good loader reload only).
- **Failed:** 3 scenarios (shared workflow compatibility; subprocess vertical proof; multi-turn behavior).
- **Blocked:** 6 scenarios due to missing deterministic harness capabilities or external prerequisites.

---

## Phase 5 — Consolidated Report Review

### Deviations from approved requirements

1. **Cross-implementation workflow compatibility is not satisfied** (Requirements 19–21). The canonical environment fallback, Liquid-compatible prompt contract, and Codex policy fields are missing or incompatible.
2. **The orchestrator effect boundary is not satisfied** (Requirements 10–16). Tracker/file/workspace I/O runs synchronously in the state owner, and concrete runner/workspace implementations are embedded directly.
3. **Continuation and max-turn requirements are not satisfied** (Requirements 64–65, 80–81).
4. **Retry eligibility and terminal release requirements are not satisfied** (Requirements 77–82).
5. **Bounded host/process shutdown is not fully satisfied** (Requirements 54, 69, 85).
6. **Hook lifecycle requirements are not satisfied for pre-agent failures** (Requirements 47, 53).
7. **Configured Codex policy/stall behavior is not satisfied** (Requirements 62, 67, 77).
8. **Harness/security test requirements are substantially incomplete** (Requirements 86–95).
9. **The status/task artifacts overstate completion**, conflicting with Requirements 108–110 and 116.

### Deviations from approved design

1. The design requires slow I/O outside the owner loop; implementation performs it inline.
2. The design specifies consumer-owned `AttemptRunner` and `Workspace` contracts; implementation depends on concrete types.
3. The design specifies a reader dispatcher with pending request channels; implementation has synchronous calls consume one shared message channel.
4. The design requires a real fake Codex subprocess for the deterministic vertical harness; implementation uses an in-memory fake agent.
5. The design requires explicit effect sequencing for cancellation, worker exit, and cleanup; implementation launches cleanup concurrently with cancellation.
6. The design requires centralized retryability; implementation retries every error.
7. The design requires immutable attempt revisions and poll-boundary application; loader behavior is partially present, but complete active/future semantics are untested.

### Test failures and evidence gaps

- No command-level unit test failed, but the green suite does not exercise most critical paths.
- Application validation explicitly failed shared workflow compatibility.
- The existing “vertical harness” passed its own assertions but failed the review scenario because it bypasses the subprocess and protocol boundary.
- Multi-turn/max-turn validation cannot pass because the implementation lacks the behavior.
- Real Linear and Codex compatibility are unvalidated.

### Blocked validation scenarios

1. Terminal transition cancellation/cleanup sequencing — blocked by missing controllable hanging process, fake clock/tick, and scheduler evidence.
2. Required-label removal — blocked by the same deterministic control gaps.
3. Complete hook lifecycle/secret validation — blocked by missing hook-order/descendant/redaction fixture.
4. Adversarial Codex protocol — blocked by missing scenario-driven fake app-server.
5. Real Linear — blocked by credentials, disposable resources, enablement, and network permissions.
6. Real Codex — blocked by installed/authenticated binary, schema/version evidence, and explicit enablement.

### Recommended remediation order

1. **Fix terminal cancellation/retry/cleanup sequencing and fresh retry preflight.** This is the highest correctness and data-safety risk.
2. **Restore the shared workflow contract.** Adopt full YAML and Liquid-compatible strict rendering; implement canonical secret fallback and Codex policy fields.
3. **Implement continuation and max-turn semantics.** Add eligibility-aware repeated turns and thread reuse.
4. **Move blocking effects outside the orchestrator owner loop and add bounded coordinated shutdown.**
5. **Guarantee `after_run` after workspace creation and make forced process reaping fully bounded.**
6. **Replace Codex request handling with a pending-request dispatcher and enforce stall timeout/policy config.**
7. **Classify retryable vs nonretryable failures centrally.**
8. **Build the scenario-driven fake Codex subprocess and required vertical/adversarial harness matrix.**
9. **Correct task/status documentation to match actual evidence.**
10. **Run opt-in real Linear and Codex smoke tests only after deterministic failures are resolved.**

### Residual risks

Even after the immediate defects are fixed, the following risks remain by design and must stay documented:

- Hooks and agent execution are trusted-environment operations, not host sandboxing.
- Canonical path checks cannot eliminate all TOCTOU attacks from a concurrent privileged actor.
- Secret redaction only catches registered exact values and is defense-in-depth.
- Real tracker and Codex schemas can change and require versioned compatibility validation.
- In-memory scheduler state is lost on restart, so external side effects must remain idempotent.
- Production load, soak, and repeated external failure recovery have not been qualified.

## Final review disposition

**REVIEWED — FIXES REQUIRED.**

The prototype has a useful skeleton and passing basic checks, but the P0 findings prevent acceptance as the approved working vertical prototype. Do not treat the current deterministic suite as proof of hardened subprocess orchestration. Address the prioritized items through **C - Fixing** and rerun the same static, local, and application validations.

---

## C - Fixing Phase 3 remediation result (June 9, 2026)

**Current disposition: RESOLVED for approved items 1–15.** Real Linear and real Codex validation is **DEFERRED by explicit user decision** and remains a residual external-compatibility risk, not a claim of completion.

### Maintainability and architectural drift — current prioritized status

- **RESOLVED — owner-loop effect boundary:** tracker polling, retry preflight, reconciliation, and cleanup now run as asynchronous effects returning generation-tagged events.
- **RESOLVED — shared workflow boundary:** the unchanged repository workflow is a compatibility fixture; strict Liquid-style variables/conditionals and canonical environment fallback replace the Go-only prompt dialect.
- **RESOLVED — dependency direction:** the orchestrator consumes narrow runner and workspace interfaces rather than concrete implementations.
- **RESOLVED — protocol architecture:** one reader dispatches request-ID responses while notifications and server requests use separate channels.
- **RESOLVED — documentation accuracy:** requirements, design, task list, architecture, security, status, and operator README now distinguish deterministic implementation from deferred external validation.

### Functional issues and errors — current prioritized status

1. **RESOLVED:** terminal cancellation records its reason, waits for worker exit, performs cleanup afterward, releases the claim after cleanup, and cannot create a retry.
2. **RESOLVED:** the loader consumes the unchanged shared repository workflow contract used by the checked-in fixture.
3. **RESOLVED:** `max_turns` is enforced with same-thread continuation and an explicit turn-limit outcome.
4. **RESOLVED:** shutdown cancels and drains active attempts within a bounded grace period.
5. **RESOLVED:** retry dispatch requires a fresh tracker preflight and rechecks eligibility and capacity.
6. **RESOLVED:** Codex response, turn, stall, approval, sandbox, retry, and max-turn configuration is applied from the immutable workflow revision.
7. **RESOLVED:** `after_run` is installed immediately after preparation and executes for pre-agent and agent failures.
8. **RESOLVED:** TERM, KILL, and final reap waits are bounded; Unix descendants are targeted as a process group.
9. **RESOLVED:** the vertical harness launches a fake app-server subprocess through the real adapter; lifecycle, malformed/interleaved/interactive protocol, continuation, workspace, process, and redaction tests supplement it.
10. **RESOLVED:** startup, preflight, reconciliation, and cleanup effect failures are emitted as structured error records.
11. **RESOLVED:** malformed protocol and interactive approval requests fail closed; bounded frames and the dispatcher are tested.
12. **RESOLVED:** retry policy is centralized by domain error category.
13. **RESOLVED:** previously ignored cleanup/reconciliation failures are logged with issue context.
14. **RESOLVED:** failed `after_create` removes partial state and existing incomplete workspaces are refused.
15. **RESOLVED:** logging-handler panic is contained by a redacted stderr fallback.

### Validation evidence

- Full package tests and the deterministic integration harness pass.
- The race detector passes across all packages.
- Vet and CLI build pass.
- Lifecycle-sensitive process, orchestrator, and integration packages pass repeated race-enabled execution.
- The unchanged `elixir/WORKFLOW.md` fixture loads and renders first-attempt and retry prompts.
- The opt-in real-smoke test remains skipped unless explicitly enabled.

### Remaining deferred validation

- **Real Linear read-only smoke:** deferred; requires a disposable Linear project, scoped API key, expected labels/states, and outbound network access.
- **Real Codex app-server smoke:** deferred; requires an installed/authenticated target Codex version, harmless workspace, model usage approval, and outbound network access.
- Arbitrary YAML features outside the shared workflow schema are intentionally unsupported by the dependency-free prototype parser.
- The workspace/process controls remain defense-in-depth rather than an OS sandbox.

## Final fixing disposition

**RESOLVED — approved deterministic findings 1–15 are implemented and validated.** External real-adapter checks remain explicitly deferred and must be completed before making a production compatibility claim.
