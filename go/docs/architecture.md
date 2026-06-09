# Go Prototype Architecture

The prototype uses a small coordination core surrounded by adapters. The orchestrator owns claims, running attempts, retry generations, reconciliation decisions, and runtime snapshots. It receives normalized issues and runner events; it does not parse YAML, call GraphQL, manipulate paths, execute hooks, or decode Codex JSON-RPC.

```mermaid
flowchart LR
  CLI[CLI / app composition] --> WF[Workflow loader]
  CLI --> O[Orchestrator]
  O --> E[Asynchronous effect boundary]
  E --> T[Tracker interface]
  T --> L[Linear adapter]
  T --> FT[Fake tracker]
  O --> R[Attempt runner]
  R --> W[Workspace and hooks]
  R --> A[Agent interface]
  A --> C[Codex app-server]
  A --> FA[Fake agent]
  W --> P[Process groups]
  C --> P
```

## Execution sequence

```mermaid
sequenceDiagram
  participant O as Orchestrator
  participant T as Tracker
  participant R as Runner
  participant W as Workspace
  participant A as Codex
  O->>T: launch asynchronous poll effect
  T-->>O: generation-tagged normalized result
  O->>O: sort, reserve, generation key
  O->>R: immutable attempt request
  R->>W: prepare and before_run
  R->>A: prompt + validated cwd
  A-->>R: normalized events/result
  R->>W: after_run
  R-->>O: categorized result
  O->>O: complete or capped retry
```

## State ownership

One orchestrator loop mutates scheduler state. Worker goroutines only perform an attempt and return generation-tagged events. Stale events are ignored. Tracker polling, retry preflight, cleanup, and reconciliation effects execute outside the owner loop and return generation-tagged events. The owner loop remains responsible only for policy and state transitions. Cancellation records its reason, waits for worker exit, and performs terminal cleanup afterward; coordinated shutdown drains active workers within a configured grace period.

## Cancellation and retry sequencing

```mermaid
sequenceDiagram
  participant O as Owner loop
  participant R as Attempt runner
  participant T as Tracker effect
  participant W as Workspace cleanup
  O->>R: cancel with terminal/ineligible/shutdown reason
  R-->>O: workerDone(generation)
  alt terminal reason
    O->>W: cleanup after worker exit
    W-->>O: cleanupDone
    O->>O: release claim; never retry
  else retryable failure or continuation
    O->>O: retain claim and arm generation-tagged retry
    O->>T: fresh issue preflight
    T-->>O: current state and labels
    O->>R: dispatch only if still eligible and capacity exists
  end
```

The Codex adapter follows the same small-core rule: a single reader dispatches responses by request ID while notifications and server requests use separate bounded channels. Interactive approval and user-input requests fail closed. Turn, stall, process-grace, and reap deadlines are independent and bounded.
