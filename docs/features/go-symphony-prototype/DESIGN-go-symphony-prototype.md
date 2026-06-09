# Go Symphony Prototype Design

**Status:** Design for approved requirements
**Feature:** Go Symphony vertical prototype
**Requirements:** [`REQUIREMENTS-go-symphony-prototype.md`](REQUIREMENTS-go-symphony-prototype.md)

## 1. Design summary

The Go prototype is a local, long-running CLI daemon organized as a small domain core surrounded by adapters. The orchestrator owns scheduling state and makes policy decisions; it never parses workflow files, calls GraphQL, manipulates paths, executes shell scripts, or speaks the Codex protocol.

A runner composes the execution pipeline for one attempt: prepare workspace, run hooks, render the prompt, run the agent client, and always attempt the post-run hook. Real and fake tracker/agent implementations share the same narrow contracts. The fake Codex is an actual subprocess, which lets deterministic tests validate framing, cancellation, process groups, timeouts, and stderr separation rather than bypassing those boundaries with mocks.

The primary hardening boundary is **workspace + subprocess containment**, not a claim of machine sandboxing. The prototype is intended for trusted/controlled deployments, uses explicit eligibility filtering, launches only inside a validated workspace, kills process groups on cancellation, redacts known secrets, and fails closed for interaction requests.

## 2. Repository layout

```text
go/
├── cmd/symphony/main.go                 # CLI parsing and process exit only
├── go.mod
├── go.sum
├── README.md                            # operator and evaluator guide
├── WORKFLOW.example.md                  # safe sample configuration
├── docs/
│   ├── architecture.md                  # finalized architecture and diagrams
│   ├── security.md                      # trust model and operational guidance
│   └── spec-status.md                   # implemented/missing matrix
├── internal/
│   ├── app/app.go                       # composition root and host lifecycle
│   ├── domain/
│   │   ├── issue.go                     # normalized issue/value types
│   │   ├── run.go                       # attempt, session, retry event types
│   │   └── errors.go                    # stable error categories
│   ├── workflow/
│   │   ├── loader.go                    # front matter + prompt body
│   │   ├── config.go                    # typed settings/defaults/validation
│   │   ├── reloader.go                  # poll-boundary last-known-good reload
│   │   └── template.go                  # strict prompt rendering
│   ├── tracker/
│   │   ├── tracker.go                   # read-only interface
│   │   ├── linear/client.go             # GraphQL adapter
│   │   └── fake/fake.go                 # scripted deterministic adapter
│   ├── orchestrator/
│   │   ├── orchestrator.go              # event loop and transitions
│   │   ├── state.go                     # private authoritative state
│   │   ├── policy.go                    # pure sorting/eligibility/capacity
│   │   └── snapshot.go                  # read-only projection
│   ├── runner/
│   │   ├── runner.go                    # one-attempt execution pipeline
│   │   └── events.go                    # normalized runner event contract
│   ├── workspace/
│   │   ├── manager.go                   # create/reuse/hooks/removal
│   │   ├── safety.go                    # canonical containment
│   │   └── hooks.go                     # shell hook lifecycle
│   ├── agent/
│   │   ├── client.go                    # normalized agent interface/events
│   │   ├── codex/client.go              # app-server adapter
│   │   ├── codex/protocol.go            # version-specific wire translation
│   │   └── codex/process.go             # transport and stderr capture
│   ├── process/
│   │   ├── process.go                   # portable process contract
│   │   ├── process_unix.go              # process groups/signals
│   │   └── process_windows.go            # explicit unsupported prototype stub
│   └── observability/
│       ├── logger.go                     # structured logger facade
│       └── redact.go                     # known-secret/output redaction
├── internal/testutil/
│   ├── fakecodex/                        # helper for subprocess scenarios
│   ├── logcapture/                       # structured event assertions
│   └── workflow/                         # workflow fixture builders
├── testdata/
│   ├── workflows/
│   └── fake-codex-scenarios/
└── integration/
    ├── harness_test.go                   # no-network vertical scenarios
    └── real_smoke_test.go                # opt-in Linear + Codex smoke profile
```

Tests normally sit beside their packages; the shown `integration/` package owns cross-component scenarios. Package names may be collapsed when implementation proves a boundary has no independent behavior, but the orchestrator may not absorb integration mechanics.

## 3. Component diagram

```mermaid
flowchart LR
    CLI[cmd/symphony] --> APP[app composition root]
    APP --> WF[workflow loader and typed config]
    APP --> ORCH[orchestrator event loop]
    APP --> LOG[structured logger]

    ORCH -->|candidate and refresh requests| TRACKER[Tracker interface]
    TRACKER --> LINEAR[Linear GraphQL adapter]
    TRACKER --> FTRACKER[Scripted fake tracker]

    ORCH -->|RunRequest| RUNNER[attempt runner]
    RUNNER --> WS[workspace manager]
    RUNNER --> PROMPT[strict prompt renderer]
    RUNNER --> AGENT[Agent interface]

    WS --> PROC[bounded process controller]
    AGENT --> CODEX[Codex app-server adapter]
    AGENT --> FCODEX[Fake Codex subprocess]
    CODEX --> PROC
    FCODEX --> PROC

    RUNNER -->|RunEvent| ORCH
    ORCH --> SNAP[runtime snapshot]
    WF -. poll-boundary config .-> ORCH
    LOG -. contextual events .- ORCH
    LOG -. contextual events .- RUNNER
    LOG -. contextual events .- WS
```

### Dependency rule

`domain` contains values only and imports no adapter package. `orchestrator` depends on tracker and runner contracts, not implementations. `runner` depends on workspace, prompt, and agent contracts. `app` is the only composition root that selects real or fake implementations.

## 4. Core contracts

The following signatures are illustrative; design intent is normative, exact names may change for idiomatic implementation.

```go
type Tracker interface {
    Candidates(ctx context.Context, cfg tracker.Query) ([]domain.Issue, error)
    IssuesByID(ctx context.Context, ids []string) ([]domain.Issue, error)
    TerminalIssues(ctx context.Context, cfg tracker.Query) ([]domain.Issue, error)
}

type AttemptRunner interface {
    Start(ctx context.Context, req runner.Request, sink chan<- runner.Event) (runner.Handle, error)
}

type Agent interface {
    Run(ctx context.Context, req agent.Request, sink chan<- agent.Event) (agent.Result, error)
}

type Workspace interface {
    Prepare(ctx context.Context, issue domain.Issue, hooks workflow.Hooks) (workspace.Info, error)
    BeforeRun(ctx context.Context, info workspace.Info, env workspace.HookEnv) error
    AfterRun(ctx context.Context, info workspace.Info, env workspace.HookEnv) error
    Remove(ctx context.Context, issue domain.Issue, hooks workflow.Hooks) error
}
```

All methods take `context.Context`. Implementations must return categorized errors while retaining wrapped causes for diagnostics. Interfaces remain consumer-owned and minimal.

## 5. Domain model

### Issue

The normalized `Issue` contains:

- stable tracker `ID`;
- human `Identifier`;
- title and description;
- priority as nullable numeric rank;
- state ID/name/type;
- project/team identifiers when available;
- labels normalized for matching while retaining display values;
- creation/update timestamps;
- optional tracker URL;
- optional branch name and parent/blocker summaries required by prompt context.

Internal maps always key by `Issue.ID`. The workspace key uses the sanitized `Identifier` and must not be used as identity.

### Attempt identity

Every launch receives:

```text
AttemptKey = issue ID + monotonically increasing generation + retry attempt
```

Every worker event and retry timer carries that key. The orchestrator discards events whose key does not equal the currently registered generation. This prevents a stale worker exit, timeout, or retry timer from releasing or mutating a newer run.

### Orchestrator state

Private state contains only coordination data:

- effective poll interval and concurrency limits;
- `running[issueID]RunningEntry`;
- `claimed[issueID]ClaimEntry`;
- `retries[issueID]RetryEntry`;
- monotonic generation counters;
- aggregate agent usage/rate-limit data;
- last-known-good config revision;
- next poll deadline and poll-in-flight flag.

It does not retain HTTP clients, paths beyond opaque workspace metadata, templates, subprocess handles beyond a runner cancellation handle, or protocol payloads.

## 6. Orchestrator design

### Event loop

One goroutine owns `State`. Producers submit typed events through a bounded channel:

- `PollDue`;
- `PollCompleted`;
- `ReconcileCompleted`;
- `DispatchChecked`;
- `WorkerStarted`;
- `WorkerEvent`;
- `WorkerExited`;
- `RetryDue`;
- `ConfigReloaded`;
- `ShutdownRequested`.

Slow I/O never runs in the state-owner goroutine. The loop issues work to small background operations and receives immutable results. It records a poll-in-flight bit so timer overlap cannot launch concurrent polls.

### Boring transition style

Each event handler performs four steps:

1. verify event generation/current ownership;
2. apply a pure state transition;
3. compute explicit effects (`fetch`, `launch`, `cancel`, `schedule`, `cleanup`, `log`);
4. execute effects outside the owner loop and return results as events.

No reflection-based state machine framework, actor framework, durable queue, or generic workflow engine is introduced.

### Candidate selection

Candidates are filtered by:

- active state;
- all required labels;
- not already claimed/running/retrying;
- no nonterminal blocker where the spec requires it;
- global capacity;
- per-state capacity.

They are sorted by:

1. non-null priority ascending, null last;
2. creation timestamp ascending;
3. identifier lexicographically;
4. stable issue ID.

A claim is installed before dispatch preflight begins. A final issue refresh may release the claim if eligibility changed.

### Retry policy

For retry number `n` (1-based):

```text
delay = min(10_000ms * 2^(n-1), max_retry_backoff_ms)
```

Overflow-safe capped arithmetic is required. The retry event carries its generation token. Terminal/ineligible refresh results remove the retry rather than launch it. Normal completion uses the same retry queue for continuation, subject to tracker eligibility and max-turn policy.

### Reconciliation

Each poll cycle refreshes all running and retrying issue IDs in batches. For each current issue:

- active + required labels: refresh cached issue context and continue;
- terminal: cancel run, remove retry, release claim, and request safe workspace cleanup;
- non-active/nonterminal or labels removed: cancel/release but preserve workspace;
- missing from response: log and preserve conservatively for that cycle; repeated missing behavior may be hardened later.

### Shutdown

On `SIGINT`/`SIGTERM`:

1. stop scheduling polls and retries;
2. cancel all current attempt contexts;
3. wait up to a configured host shutdown grace period;
4. rely on runner/process escalation to terminate descendants;
5. flush best-effort logs and exit nonzero only for abnormal host failure.

## 7. Poll-boundary workflow reload

The `workflow.Reloader` stores the last successful file identity and parsed effective configuration. At the start of every poll:

1. stat/read the workflow;
2. parse and fully validate it;
3. if valid and changed, publish a new immutable revision;
4. if invalid and a prior revision exists, retain it and log the categorized error;
5. if invalid at startup, fail startup.

Each attempt captures one immutable workflow revision. Reloads change future scheduling and attempts; they do not mutate an already-running attempt. Poll interval changes are applied when the next tick is scheduled. This differs from immediate filesystem watching and is recorded in `spec-status.md`.

## 8. Runner pipeline

The runner owns execution mechanics for one attempt:

```text
Prepare/reuse workspace
  -> after_create (only if newly created)
  -> before_run
  -> strict prompt render
  -> agent Run
  -> after_run (always if workspace exists; failure logged/ignored)
  -> normalized result
```

The runner emits lifecycle events but does not decide retry policy. It reports whether failure occurred during workspace, hook, prompt, launch, protocol, timeout, interaction, cancellation, or agent completion. The orchestrator maps that result to release/retry based on current tracker eligibility.

`after_run` runs from a detached cleanup context with its own hook timeout so cancellation of the agent does not automatically skip cleanup. Host shutdown still bounds the total cleanup window.

## 9. Workspace safety design

### Workspace key

The key is produced by replacing every byte/rune outside `[A-Za-z0-9._-]` with `_`. Empty, `.` and `..` results are rejected rather than used. Collision risk is detected by storing a small ownership marker containing the tracker issue ID; a pre-existing workspace owned by a different issue fails closed.

### Canonical containment

Safety checks use both lexical and filesystem-aware validation:

1. normalize and absolutize the configured root;
2. reject unsafe root choices such as filesystem root;
3. create root with restrictive permissions when missing;
4. canonicalize the nearest existing ancestors with symlink resolution;
5. form the candidate from `root + sanitized key` only;
6. use `filepath.Rel(canonicalRoot, canonicalCandidate)` and require a non-empty relative path that is neither `..` nor prefixed by `../`;
7. inspect every existing path component with `Lstat`/symlink evaluation;
8. re-run validation immediately before sensitive operations;
9. for deletion, open/check the parent and refuse root equality.

The implementation must document remaining time-of-check/time-of-use limits. The prototype will not claim race-proof containment against a concurrent privileged attacker; deployment guidance will require a dedicated OS user and restricted workspace-root permissions.

### Hooks

Hooks run as `bash -lc <script>` (or the documented POSIX fallback) in the validated workspace. Issue values enter the environment using names such as `SYMPHONY_ISSUE_ID` and `SYMPHONY_ISSUE_IDENTIFIER`; they are never concatenated into the script. A bounded ring/tail buffer captures output. Known secrets are replaced before structured logging.

## 10. Process lifecycle design

On Unix, every child starts in a new process group. Cancellation is:

1. send `SIGTERM` to the group;
2. continue draining stdout/stderr;
3. wait for a short grace period;
4. send `SIGKILL` to the group;
5. `Wait` exactly once and close transport readers.

The process wrapper owns all `Wait` calls to avoid races. It exposes independent protocol stdout and diagnostic stderr. Windows is not a supported prototype runtime; its build-tagged implementation returns a clear unsupported error rather than silently using weaker semantics.

## 11. Codex adapter design

### Protocol authority and compatibility

`SPEC.md` defines Symphony behavior, not exact Codex wire shapes. Before implementing the real adapter, implementation must inspect the installed target Codex version's official app-server documentation or generated schema and record the validated version in `go/docs/spec-status.md` or the README. Version-specific request/notification decoding stays in `internal/agent/codex`.

The normalized boundary recognizes:

- server initialization/readiness;
- thread creation/resumption;
- turn creation and identity;
- streamed agent messages and lifecycle events;
- usage and rate-limit updates;
- turn completion/failure/cancellation;
- command/file-change approval requests;
- user-input requests;
- client-side tool calls.

Unknown notifications are logged at debug level and otherwise ignored unless they invalidate an outstanding request. Unknown requests receive a structured unsupported response.

### Request correlation and framing

A single reader goroutine owns protocol stdout and decodes frames up to 10 MB. It routes correlated responses to pending request channels and notifications to the session event stream. A writer mutex serializes outbound frames. Pending requests are failed when the process exits or context closes.

Protocol parse failures include bounded/redacted context but never dump unbounded raw frames. Diagnostic stderr is drained concurrently into a bounded buffer and contextual logs.

### Interaction policy

The prototype documents a non-interactive policy:

- approval request: deny/reject using the targeted protocol and fail the attempt if continuation is unsafe;
- user-input request: respond unsupported/cancel using the targeted protocol and return `input_required`;
- unsupported tool call: structured failure response;
- no request may remain unanswered until an unbounded wait.

The exact response shape is determined during implementation from the target protocol schema.

## 12. Fake Codex subprocess

A small helper program is built during tests or invoked through the test binary helper-process pattern. Scenarios are selected through a fixture path/environment variable, not shell-generated JSON. It can:

- complete initialization/thread/turn normally;
- emit configurable streaming events and usage;
- write diagnostics to stderr;
- emit malformed or oversized frames;
- delay or omit responses;
- request approval/input/tool execution;
- exit with configured status;
- spawn a descendant and hang;
- record its cwd and received prompt to an evidence file;
- handle or ignore termination to test escalation.

This subprocess is the agent boundary in deterministic vertical tests; it exercises the real Codex transport/process code where practical, with only protocol fixtures substituted.

## 13. Linear adapter design

The adapter uses `net/http` with context deadlines and a small GraphQL request/response envelope. It sends bearer/API-key authorization according to Linear's required scheme, but the secret is stored in a redacted wrapper and never formatted by error messages.

Operations are separate methods/queries for:

- candidate issues in configured project and active states;
- issues by stable IDs for reconciliation/retry preflight;
- terminal issues for startup cleanup.

Pagination is handled until exhaustion or a documented safety limit. GraphQL top-level errors produce a categorized GraphQL error even when HTTP status is successful. Non-2xx status, transport failures, invalid JSON, and malformed issue records remain distinct.

The adapter is read-only. Required-label and state rules are applied defensively after normalization even if queries filter server-side.

## 14. Observability design

Use Go's structured `log/slog` through a thin project facade. The facade:

- standardizes event names and levels;
- adds issue/session/attempt context;
- applies known-secret redaction to string attributes;
- truncates child output;
- recovers from sink-handler failures where possible;
- supports an in-memory handler for assertions.

No raw workflow config or environment map is logged. Runtime snapshots are immutable copies requested through the orchestrator event loop and contain no secrets or subprocess handles.

## 15. Trust-boundary diagram

```mermaid
flowchart TB
    subgraph TrustedControl[Symphony control process]
      WF[Repository-owned WORKFLOW.md\ntrusted hooks and policy]
      ORCH[Small orchestrator]
      SAFE[Path validation + process controller]
      REDACT[Structured logging + redaction]
    end

    subgraph ExternalInput[Potentially untrusted external input]
      ISSUE[Linear issue fields and labels]
      REPO[Workspace repository contents]
      EVENTS[Agent protocol payloads]
    end

    subgraph RestrictedExecution[Per-issue execution boundary]
      ROOT[Restricted workspace root]
      WSA[Issue workspace A]
      HOOK[Hook process group]
      CODEX[Codex app-server process group]
    end

    ISSUE --> ORCH
    WF --> ORCH
    ORCH --> SAFE
    SAFE --> ROOT
    ROOT --> WSA
    REPO --> WSA
    WSA --> HOOK
    WSA --> CODEX
    CODEX --> EVENTS
    EVENTS --> ORCH
    ORCH --> REDACT

    OS[Host OS, credentials, network] --- RestrictedExecution
```

### Trust statement

- `WORKFLOW.md` and hooks are trusted administrative configuration.
- Issue data, repository contents, agent output, and tool arguments are not assumed safe.
- Workspace containment reduces accidental filesystem scope; it is not a host sandbox.
- Codex approval/sandbox policy remains an independent control.
- Operators should run Symphony as a dedicated unprivileged user with a restricted workspace root and minimum credentials.

## 16. Issue-run sequence

```mermaid
sequenceDiagram
    participant Timer
    participant O as Orchestrator
    participant W as Workflow Reloader
    participant T as Tracker
    participant R as Runner
    participant M as Workspace Manager
    participant A as Agent Adapter
    participant P as Child Process

    Timer->>O: PollDue
    O->>W: reload and validate
    W-->>O: immutable config revision
    O->>T: candidates(config)
    T-->>O: normalized issues
    O->>O: filter, sort, reserve capacity
    O->>T: revalidate selected issue
    T-->>O: current eligible issue
    O->>R: Start(AttemptKey, issue, revision)
    R->>M: prepare/reuse + hooks
    M-->>R: validated workspace
    R->>R: strict prompt render
    R->>A: Run(workspace, prompt, policy)
    A->>P: launch in new process group
    P-->>A: initialized/thread/turn/events
    A-->>R: normalized events
    R-->>O: WorkerEvent(AttemptKey)
    P-->>A: completed or failed
    A-->>R: result
    R->>M: after_run
    R-->>O: WorkerExited(AttemptKey, result)
    O->>O: release or schedule capped retry
```

A concurrent reconciliation path may call `IssuesByID`; an ineligible result causes the orchestrator to cancel the runner handle, which propagates through the agent context to process-group termination.

## 17. Error model

Errors use stable categories and wrapped causes. Initial categories include:

- workflow: missing, unreadable, malformed front matter, invalid config, invalid template;
- tracker: auth missing, transport, HTTP status, GraphQL, decode, malformed payload;
- workspace: unsafe root, invalid key, collision, containment, create, hook failure, hook timeout, remove;
- agent: not found, invalid cwd, startup timeout, response timeout, turn timeout, stall timeout, protocol, process exit, turn failed, cancelled, input required, approval denied, unsupported tool;
- host: startup, shutdown timeout, invariant violation.

Logs use categories, not secret-bearing raw request bodies. Retryability is decided centrally from categories plus current tracker state, not ad hoc string matching.

## 18. Test architecture

### Unit tests

- workflow delimiter/YAML/schema/default/environment/path behavior;
- strict templates and continuation prompt generation;
- issue normalization, labels, eligibility, sorting;
- pure orchestrator transitions, attempt generations, capacity, backoff overflow/cap;
- workspace key sanitization and containment;
- redaction and bounded buffers;
- protocol request correlation and normalized-event mapping.

### Filesystem/process integration tests

- new/reused workspace and ownership marker;
- all hook failure semantics;
- symlink and lexical escapes;
- process group graceful and forced termination;
- child/descendant reaping;
- stdout/stderr isolation and output bounds.

### Deterministic vertical harness

At minimum:

1. eligible issue completes through fake tracker and fake Codex;
2. failed attempt retries with expected attempt context;
3. terminal transition cancels a hanging process and cleans safely;
4. required-label removal cancels without terminal cleanup;
5. malformed/oversized protocol output fails without daemon crash;
6. invalid workflow reload retains last known good revision;
7. two issues respect global/per-state capacity;
8. stale worker/timer events cannot affect a replacement attempt;
9. secrets are absent from captured structured logs.

### Race and repetition

Run `go test -race ./...`. Repeat concurrency/process tests where practical (`-count=10`) to expose lifecycle races. Tests use deadlines and cleanup hooks so a failure cannot leave hanging children.

### Real smoke profile

Real integration is opt-in through explicit environment variables/build tag or a separate command. It skips with a precise prerequisite list unless enabled. It uses:

- a disposable Linear project/issue or tightly filtered existing test project;
- required opt-in labels;
- a temporary workspace root;
- a harmless workflow that creates a known artifact;
- an installed/authenticated compatible `codex app-server`;
- cleanup instructions/evidence.

## 19. CLI and operator experience

Initial CLI shape:

```text
symphony [path-to-WORKFLOW.md]
```

Optional flags are limited to host concerns such as log format/level; workflow policy remains in `WORKFLOW.md`. Startup validates the complete workflow and required real-adapter prerequisites. Signals trigger bounded shutdown. Exit codes distinguish clean shutdown, startup/config failure, and abnormal host failure.

The README exposes a no-credentials assessment path first, then real integration instructions. A safe example workflow uses a temporary workspace and an `after_create` hook that copies or initializes a harmless local fixture.

## 20. Specification coverage document

`go/docs/spec-status.md` is created during implementation from the requirements' initial gap table. Each applicable Section 18.1 item receives one of:

- **Implemented** — deterministic coverage and file/test references;
- **Partial** — exact supported subset and missing semantics;
- **Deferred** — reason and intended architecture;
- **Not applicable** — only with justification;
- **Requires real validation** — implementation exists but compatibility depends on credentials/external service.

The document also lists optional Section 18.2 features and operational Section 18.3 validation separately, preventing a prototype pass from being represented as full conformance.

## 21. Key design decisions and rejected alternatives

### Single-owner state instead of locks across scheduler maps

Chosen to make reservations, retries, and stale-event rejection auditable. Background I/O remains concurrent; only state mutation is serialized.

### Real fake subprocess instead of only an in-memory mock

Chosen because process groups, framing, stderr, cancellation, hangs, and descendants are core risks that an in-memory mock cannot validate.

### Poll-boundary reload instead of filesystem watcher

Chosen to reduce concurrent configuration complexity while retaining predictable dynamic updates. Immediate watching remains a clearly documented conformance gap.

### Narrow interfaces instead of a generic plugin framework

Chosen to keep the prototype small. Future trackers/runners can implement the same consumer-owned contracts without a registration framework.

### No Symphony OS sandbox in the prototype

Chosen for portability and scope control. The design still isolates workspaces/process groups and explicitly documents that these controls do not replace Codex sandboxing or host isolation.

### Read-only tracker integration

Chosen to preserve the specification boundary: workflow/tooling owns ticket mutation. This also limits credential scope for the scheduler.

## 22. Implementation risks and mitigations

| Risk | Mitigation |
|---|---|
| Codex protocol changes | Verify installed official schema; isolate protocol translation; real smoke profile |
| Symlink/TOCTOU workspace escape | repeated canonical checks, ownership marker, restricted root permissions, documented residual risk |
| Child descendants survive cancellation | process groups, TERM/KILL escalation, integration tests |
| Scheduler race double-dispatches issue | claim-before-launch and generation-tagged events |
| Invalid reload destabilizes active work | immutable per-attempt revision and last-known-good config |
| Secret leaks through errors/output | secret registry, redaction, bounded output, no raw config/request logs |
| Fake tests diverge from real services | protocol fixtures plus optional real adapter smoke tests |
| Orchestrator grows integration logic | package dependency tests/review rule; effects and adapters remain external |
| Hooks execute dangerous code | explicit trusted-config model, controlled cwd, timeout, process group, operator documentation |

## 23. Design completion criteria

This design is ready for planning when the task list:

- maps implementation tasks to every requirements section;
- schedules harness/security work alongside each functional boundary;
- includes documentation and spec-status work before final validation;
- reserves a protocol-verification task before Codex adapter coding;
- includes deterministic quality gates and opt-in real smoke validation;
- preserves a review checkpoint ensuring the orchestrator remains small and integration-free.

## 24. Post-review remediation design

The owner loop remains deliberately small: it owns claims, running/retry generations, cancellation reasons, and policy decisions. Polling, retry preflight, reconciliation fetches, and cleanup are asynchronous effects that return typed events. A terminal transition records `terminal`, cancels the worker, ignores retryable-looking cancellation results, waits for `workerDone`, then starts cleanup. Label/inactive cancellation records `ineligible` and preserves the workspace. Shutdown records `shutdown`, cancels every worker, and drains worker events until empty or the bounded host grace expires.

Retry entries retain their claim and include an immutable generation. Timer expiry launches a fresh issue lookup; dispatch occurs only after state, labels, blockers, and capacity are revalidated. Error-category retry policy is centralized rather than inferred independently by workers.

The workflow boundary implements the strict shared contract rather than a Go-specific dialect: the unchanged repository workflow is a fixture, canonical environment fallback is applied, policy maps are preserved, and the prompt renderer supports strict Liquid-style variables and nested conditionals used by the shared prompt. Arbitrary YAML extensions remain outside prototype scope and are documented.

The Codex transport has one stdout reader and a pending-response table keyed by request ID. Notifications and server requests are separate streams. The adapter enforces response, turn, stall, process-grace, and reap deadlines; rejects interactive requests; reuses the thread for bounded continuation turns; and reports a distinct turn-limit outcome.

Workspace preparation is transactional at prototype scale: ownership is written first, `after_create` runs, and the prepared marker is written last. Failure removes partial state. Runner cleanup installs `after_run` immediately after successful preparation. Process groups use bounded TERM/KILL/reap escalation, and logging panics are contained by a redacted fallback path.

```mermaid
flowchart LR
  O[Small owner loop] -->|launch effect| E[Poll / preflight / cleanup]
  E -->|generation-tagged event| O
  O -->|immutable attempt| R[Runner]
  R --> W[Transactional workspace + hooks]
  R --> C[Codex adapter]
  C --> D[Request-ID dispatcher]
  C --> P[Bounded process group lifecycle]
  O -->|terminal: cancel, wait, then cleanup| W
```
