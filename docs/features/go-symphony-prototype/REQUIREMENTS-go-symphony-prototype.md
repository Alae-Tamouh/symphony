# Go Symphony Prototype Requirements

**Status:** Approved
**Feature:** Go Symphony vertical prototype
**Source of truth:** [`SPEC.md`](../../../SPEC.md), with the deliberate prototype deviations recorded below.

## 1. Purpose

Build a runnable Go implementation of Symphony that demonstrates the complete local control flow from tracker polling through isolated agent execution. The implementation must keep orchestration small and unsurprising while treating workspace safety, subprocess containment, failure handling, and deterministic harness tests as first-class product work.

The prototype is production-shaped but is not claimed to satisfy every item in `SPEC.md` Section 18.1. It includes real Linear and Codex adapters, while its default assessment path uses local deterministic fakes and requires neither credentials nor network access.

## 2. Product and scope requirements

1. Add the Go implementation alongside, without replacing or modifying the role of, the Elixir implementation.
2. Place the implementation under `go/`.
3. Use Go module path `github.com/openai/symphony/go` unless implementation discovers a concrete module-resolution conflict.
4. Deliver a runnable vertical prototype, not merely interfaces or package scaffolding.
5. Include real read-only Linear and Codex app-server adapters.
6. Make the default build and test suite independent of real Linear, Codex, credentials, and network access.
7. Preserve the language-neutral behavior and domain vocabulary of `SPEC.md` where implemented.
8. Explicitly trace and document every deliberate deviation or deferral from the specification.
9. Defer the optional dashboard, SSH workers, scheduler persistence, dynamic client-side tools, tracker writes, and multiple tracker adapters from the prototype.

## 3. Architecture requirements

10. Keep the orchestrator a small coordination component.
11. Give one event loop, or an equivalent single owner, exclusive ownership of mutable scheduling state.
12. Limit the orchestrator to polling, eligibility, reservations, concurrency, retries, reconciliation, cancellation, and runtime-state projection.
13. Keep GraphQL, YAML, prompt rendering, filesystem operations, shell execution, logging sinks, and Codex wire-protocol mechanics outside the orchestrator.
14. Separate workflow loading, typed configuration, tracker integration, prompt rendering, workspace management, process execution, agent protocol, and observability behind narrow boundaries.
15. Keep the tracker boundary read-only; the orchestrator must not mutate issues, comments, or tracker state.
16. Use dependency direction that points from bootstrap and adapters toward small domain contracts, never from domain/orchestration into concrete integrations.
17. Document package boundaries, state ownership, execution flow, dependency direction, and trust boundaries.
18. Include component, issue-run sequence, and security/trust-boundary diagrams.

## 4. Workflow and configuration requirements

19. Consume the core `WORKFLOW.md` schema and semantics from `SPEC.md` Sections 5 and 6.
20. Keep core workflow files compatible with both the Go and Elixir implementations.
21. Put any Go-only experimental settings under an explicitly documented extension namespace.
22. Resolve workflow paths from an explicit CLI path first and `./WORKFLOW.md` otherwise.
23. Parse optional YAML front matter and a trimmed Markdown prompt body.
24. Reject unreadable files, malformed YAML, non-object front matter, and invalid typed settings with categorized errors.
25. Provide typed configuration with documented defaults and `$VAR` environment resolution.
26. Resolve relative workspace roots against the workflow file directory, expand `~`, and normalize the result to an absolute path.
27. Validate dispatch-critical tracker, workspace, agent, hook, and Codex settings before dispatch.
28. Render prompts strictly with `issue` and `attempt` values; missing variables or invalid template access must fail the attempt.
29. Reload and validate the workflow at poll boundaries.
30. Preserve the last known good workflow after an invalid poll-boundary reload and emit an operator-visible error.
31. Document filesystem watcher-based immediate reload as deferred from the prototype.

## 5. Tracker requirements

32. Define a read-only tracker interface for candidate retrieval, issue-state refresh by IDs, and terminal-issue retrieval.
33. Implement a real Linear GraphQL adapter.
34. Implement a deterministic fake tracker capable of scripted snapshots, delays, and errors.
35. Normalize tracker payloads into a stable issue model using tracker issue IDs as internal keys and identifiers for human output/workspace naming.
36. Apply project, required-label, active-state, and terminal-state eligibility rules consistently to initial dispatch, retry, and reconciliation.
37. Bound tracker requests by context deadlines.
38. Never log API keys, authorization headers, or resolved secret values.
39. Keep GraphQL response errors distinct from transport, decoding, and authorization failures.

## 6. Workspace and hook requirements

40. Map each issue to a deterministic workspace directory derived from its sanitized identifier.
41. Permit only `[A-Za-z0-9._-]` in the workspace key and replace every other character with `_`.
42. Ensure every issue workspace is a strict canonical descendant of one configured workspace root.
43. Reject workspace-root equality, path traversal, absolute escape, lexical-prefix confusion, and symlink-based escape.
44. Revalidate containment before workspace creation/reuse, every hook, agent launch, and workspace removal.
45. Preserve workspaces after successful runs for continuation and operator inspection.
46. Clean terminal-issue workspaces during startup cleanup and active-run terminal transitions.
47. Support `after_create`, `before_run`, `after_run`, and `before_remove` hooks with the failure semantics in `SPEC.md`.
48. Treat hooks as trusted repository-owned shell code and clearly document that trust decision.
49. Execute hooks through a POSIX shell with the issue workspace as `cwd`.
50. Pass issue metadata through environment variables rather than interpolating issue content into scripts.
51. Enforce the configured hook timeout, defaulting to 60 seconds.
52. On timeout or cancellation, terminate the hook's process group and reap the process.
53. Bound captured hook stdout/stderr and redact configured/resolved secrets before logging.
54. Make cleanup idempotent and safe when the target does not exist.

## 7. Agent execution requirements

55. Implement a real Codex app-server subprocess adapter.
56. Treat the targeted installed Codex app-server documentation/generated schema as authoritative for protocol method and payload shapes.
57. Keep Codex protocol types and version-specific translation inside the Codex adapter.
58. Make the launch command configurable and default it to `codex app-server` via the specification's shell launch contract.
59. Start the app-server with the per-issue workspace as the process `cwd`, and reject launch if validated `cwd` differs from the workspace.
60. Keep protocol stdout separate from diagnostic stderr.
61. Bound protocol line/frame size to 10 MB.
62. Enforce startup/read, turn, stall, graceful-shutdown, and forced-termination bounds where applicable.
63. Initialize a session, create or resume a thread, start turns, and derive `session_id` from thread and turn identities.
64. Use the original rendered prompt only for the first turn and continuation guidance for later turns in the same worker.
65. Enforce configured maximum turns.
66. Forward normalized lifecycle, message, usage, rate-limit, completion, and failure events to the runner/orchestrator boundary without exposing wire details.
67. Follow a documented non-interactive fail-closed policy for approval and user-input requests so no session can wait indefinitely.
68. Reject unsupported client-side tool calls without stalling the session.
69. Terminate and reap the complete process group on cancellation, timeout, or shutdown escalation.
70. Normalize agent failures into stable categories before returning them to orchestration.
71. Provide a local fake Codex subprocess that exercises real process, stream, JSON-line, timeout, and cancellation behavior without a Codex installation.

## 8. Scheduling and recovery requirements

72. Poll at the effective configured cadence.
73. Keep at most one poll cycle in flight.
74. Enforce global concurrency and configured per-state concurrency limits.
75. Deterministically sort candidates by priority, creation time, identifier, then stable issue ID.
76. Reserve an issue before launching its worker so duplicate polls and retries cannot double-dispatch it.
77. Revalidate an issue immediately before dispatch when needed to close poll/launch races.
78. Reconcile active runs with tracker state and current required-label eligibility.
79. Cancel and release runs that become terminal or otherwise ineligible.
80. Schedule transient failures using exponential backoff capped by `agent.max_retry_backoff_ms`.
81. Support continuation retries after normal worker completion according to the prototype's documented semantics.
82. Ensure stale timer, worker, and event messages cannot mutate a newer attempt by using attempt/generation identities.
83. Do not persist exact scheduler state across process restarts.
84. Recover through tracker/filesystem observation, startup terminal cleanup, and ordinary redispatch.
85. Document restart limitations and duplicate-side-effect risks.

## 9. Security and harness requirements

86. Treat security and deterministic harness work as first-class implementation work, not follow-up hardening.
87. State that the prototype targets trusted or controlled environments and relies on Codex policy plus Symphony workspace/process controls, not on an OS sandbox supplied by Symphony.
88. Use temporary isolated workspace roots in tests.
89. Test traversal, lexical-prefix confusion, symlink escapes, root removal, unsafe identifiers, and cleanup idempotence.
90. Test hook success, fatal/nonfatal failure semantics, output bounds, timeout, cancellation, and descendant-process cleanup.
91. Test malformed JSON, oversized frames, startup timeout, turn timeout, process crash, process hang, forced termination, approval requests, user-input requests, unsupported tools, and stderr separation.
92. Test candidate ordering, concurrency limits, duplicate reservation, reconciliation cancellation, stale events, retries, and reload behavior.
93. Test that known secret values and auth headers do not appear in logs or errors.
94. Run concurrency-sensitive packages under Go race detection.
95. Make real integration tests opt-in and report absent prerequisites as skips rather than passes.
96. Use Linux as the primary process-hardening target while keeping package behavior portable to macOS where practical.
97. Isolate OS-specific process-group handling behind a small internal package.
98. Do not add namespace, seccomp, container, or VM sandboxing in this prototype.

## 10. Observability requirements

99. Emit structured logs for workflow validation, polling, dispatch, workspace lifecycle, hooks, runner lifecycle, retries, cancellation, cleanup, and shutdown.
100. Include `issue_id`, `issue_identifier`, and `session_id` when that context exists.
101. Ensure logging sink failures do not crash orchestration.
102. Prevent logs from including secrets, raw authorization values, or unbounded child-process output.
103. Provide a test-observable runtime snapshot of running, claimed, retrying, and aggregate session state without making it a correctness dependency.
104. Do not require a web dashboard in the prototype.

## 11. Documentation requirements

105. Add a Go README covering prerequisites, build, configuration, running, shutdown, tests, deterministic assessment, real integration, logs, security posture, limitations, and troubleshooting.
106. Include a safe example workflow.
107. Document the chosen architecture and all diagrams in repository Markdown.
108. Maintain a specification-status matrix with `Implemented`, `Partial`, `Deferred`, `Not applicable`, and `Requires real validation` statuses.
109. For every missing or partial behavior, cite the relevant `SPEC.md` section, explain the gap, and suggest a future implementation direction.
110. Clearly distinguish what the deterministic harness proves from what requires real Linear/Codex validation.
111. List all prerequisites for minimum local assessment, stronger local assessment, and real integration assessment.

## 12. Validation and delivery requirements

112. The default validation set must include Go formatting, unit tests, deterministic integration/harness tests, race detection, vetting, and binary compilation.
113. Default deterministic validation must require no credentials and no network.
114. Provide an opt-in smoke profile for the real Linear and Codex adapters.
115. Real smoke tests must use disposable issue data, an isolated workspace root, and harmless expected side effects.
116. Validate the completed implementation against this requirements document and record any remaining deviations in the status matrix.
117. Commit completed work on the current branch and create a pull request record.

## 13. Explicitly deferred or incomplete specification areas

The design and final status matrix must track these initial planned gaps. Discovery during implementation may add more, but may not silently remove any item.

| Area | Initial prototype status | Relevant specification | Intended follow-up |
|---|---|---|---|
| Filesystem watcher for immediate workflow reload | Deferred; reload at poll boundaries | 6.2, 17.1, 18.1 | Add watcher with debounce and last-known-good application |
| HTTP dashboard and REST API | Deferred | 13.7, 18.2 | Add read-only adapter over runtime snapshot |
| SSH workers | Deferred | Appendix A | Add execution transport without changing orchestrator policy |
| Persistent retry/session state | Deferred | 14.3, 18.2 | Add optional durable scheduler journal |
| `linear_graphql` client tool | Deferred | 10.5, 18.2 | Add separately permissioned client-side tool |
| First-class tracker writes | Deferred | 11.5, 18.2 | Add explicit write service only after policy design |
| Multiple tracker adapters | Deferred | 18.2 | Keep tracker interface ready for future adapters |
| Symphony-provided OS sandbox | Not included | 15.1, 15.5 | Evaluate container/VM isolation as deployment profile |
| Rich token/rate-limit presentation | Partial/minimal aggregation | 13.5, 17.6 | Expand after real protocol validation |
| Production soak/load qualification | Deferred | 17.8, 18.3 | Add long-running and failure-injection profiles |
| Real Codex protocol compatibility | Requires real validation | 10, 17.5 | Verify against installed target version/schema |
| Real Linear auth/query compatibility | Requires real validation | 11, 17.3 | Run isolated credentialed smoke test |

## 14. Acceptance model

The prototype is accepted when:

- its binary can run from a valid workflow;
- the deterministic harness demonstrates poll-to-subprocess execution and safe termination;
- unit and harness suites exercise the required failure and security cases;
- real adapters compile and have opt-in smoke paths;
- the orchestrator remains limited to coordination concerns;
- documentation explains operation, architecture, trust assumptions, implemented coverage, and missing spec work;
- all required local quality gates pass, or environment-dependent gates are explicitly reported as blocked/skipped.

## 15. Post-review clarified requirements (approved remediation)

118. Tracker polls, retry preflight, reconciliation, and workspace cleanup must execute outside the scheduler state-owner loop and return generation-tagged events.
119. Terminal cancellation must wait for the attempt worker to exit before workspace cleanup, release the claim only after cleanup, and never schedule a retry for that cancellation.
120. Ineligibility caused by label or active-state changes must cancel without terminal cleanup; shutdown must cancel and drain active workers within a bounded grace period.
121. A retry event must retain the issue claim and fetch fresh issue state, labels, blockers, and current capacity before dispatch.
122. Retryability must be centralized by error category; workflow, ownership, and policy failures are non-retryable by default.
123. The Go workflow implementation must load the unchanged shared repository workflow contract, including canonical `LINEAR_API_KEY` fallback, lowercase Liquid-style prompt variables, nullable attempt conditionals, and Codex policy maps. Unsupported syntax must fail closed.
124. The agent adapter must enforce `max_turns`, retain the thread across continuation turns, distinguish turn-limit completion, enforce stall timeout, and route concurrent responses by request ID.
125. Approval and user-input requests must fail closed; malformed and oversized protocol frames must terminate the session safely.
126. Once a workspace is prepared, `after_run` must execute on all subsequent exit paths. A failed `after_create` must remove partial workspace state, and existing incomplete workspaces must be refused.
127. Hook and agent process termination must bound TERM grace, KILL escalation, and final reap waiting, and must target Unix process groups where supported.
128. Logging failures must not crash orchestration and fallback diagnostics must remain redacted.
129. The deterministic vertical harness must launch a local fake app-server subprocess through the real Codex adapter and record enough transcript evidence to verify cwd, prompt, turns, and completion without credentials or network access.
130. Real Linear and real Codex smoke validation remains explicitly deferred and may not be represented as completed until separately enabled and evidenced.
