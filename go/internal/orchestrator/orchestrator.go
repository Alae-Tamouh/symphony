package orchestrator

import (
	"context"
	"errors"
	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/observability"
	"github.com/openai/symphony/go/internal/runner"
	"github.com/openai/symphony/go/internal/tracker"
	"github.com/openai/symphony/go/internal/workflow"
	"sort"
	"strings"
	"time"
)

type cancellationReason string

const (
	cancelNone       cancellationReason = ""
	cancelTerminal   cancellationReason = "terminal"
	cancelIneligible cancellationReason = "ineligible"
	cancelShutdown   cancellationReason = "shutdown"
)

type running struct {
	key      domain.AttemptKey
	issue    domain.Issue
	cancel   context.CancelFunc
	threadID string
	reason   cancellationReason
	cleanup  bool
}
type RetryEntry struct {
	IssueID, Identifier, ThreadID string
	Generation                    uint64
	Attempt                       int
	DueAt                         time.Time
	LastError                     domain.Category
}
type Snapshot struct {
	Running, Claimed, Completed int
	Retries                     map[string]int
	ShuttingDown                bool
}
type AttemptRunner interface {
	Run(context.Context, runner.Request, chan<- runner.Event) runner.Result
}
type WorkspaceCleaner interface {
	Remove(context.Context, domain.Issue, workflow.HooksConfig) error
}
type Orchestrator struct {
	Tracker               tracker.Tracker
	Runner                AttemptRunner
	Workspace             WorkspaceCleaner
	Reload                *workflow.Reloader
	Logger                *observability.Logger
	ShutdownGrace         time.Duration
	events                chan any
	running               map[string]running
	claimed, completed    map[string]bool
	retries               map[string]RetryEntry
	generation, pollToken uint64
	revision              workflow.Revision
	polling, shuttingDown bool
}
type tick struct{}
type pollResult struct {
	token                         uint64
	revision                      workflow.Revision
	reloadErr, error              error
	candidates, current, terminal []domain.Issue
}
type workerDone struct{ result runner.Result }
type retryDue struct{ entry RetryEntry }
type retryPreflight struct {
	entry RetryEntry
	issue *domain.Issue
	err   error
}
type cleanupDone struct {
	issue domain.Issue
	err   error
}
type snapshotReq struct{ reply chan Snapshot }

func (o *Orchestrator) Run(ctx context.Context) error {
	if o.events == nil {
		o.events = make(chan any, 512)
	}
	o.running = map[string]running{}
	o.claimed = map[string]bool{}
	o.completed = map[string]bool{}
	o.retries = map[string]RetryEntry{}
	rev, _, err := o.Reload.Reload()
	if err != nil {
		return err
	}
	o.revision = rev
	if o.ShutdownGrace <= 0 {
		o.ShutdownGrace = 10 * time.Second
	}
	go o.startupCleanup(ctx, rev)
	timer := time.NewTimer(0)
	defer timer.Stop()
	var shutdown <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			if !o.shuttingDown {
				o.shuttingDown = true
				for id, r := range o.running {
					r.reason = cancelShutdown
					r.cancel()
					o.running[id] = r
				}
				t := time.NewTimer(o.ShutdownGrace)
				defer t.Stop()
				shutdown = t.C
				if len(o.running) == 0 {
					return nil
				}
			}
		case <-shutdown:
			return domain.Wrap(domain.ErrHost, "shutdown timeout", context.DeadlineExceeded)
		case <-timer.C:
			if !o.shuttingDown {
				o.startPoll(ctx)
			}
			timer.Reset(o.revision.Config.Polling.Interval)
		case raw := <-o.events:
			switch ev := raw.(type) {
			case pollResult:
				o.applyPoll(ctx, ev)
			case runner.Event:
				o.onEvent(ctx, ev)
			case workerDone:
				o.finish(ctx, ev.result)
				if o.shuttingDown && len(o.running) == 0 {
					return nil
				}
			case retryDue:
				o.startRetryPreflight(ctx, ev.entry)
			case retryPreflight:
				o.applyRetryPreflight(ctx, ev)
			case cleanupDone:
				if ev.err != nil {
					o.logError(ctx, "workspace_cleanup_failed", ev.err, ev.issue)
				}
			case snapshotReq:
				ev.reply <- o.snapshot()
			}
		}
	}
}
func (o *Orchestrator) startupCleanup(ctx context.Context, rev workflow.Revision) {
	xs, err := o.Tracker.TerminalIssues(ctx, rev.Config.Tracker)
	if err != nil {
		o.logError(ctx, "startup_terminal_fetch_failed", err, domain.Issue{})
		return
	}
	for _, i := range xs {
		o.startCleanup(ctx, i)
	}
}
func (o *Orchestrator) startPoll(ctx context.Context) {
	if o.polling {
		return
	}
	o.polling = true
	o.pollToken++
	token := o.pollToken
	rev := o.revision
	ids := make([]string, 0, len(o.running))
	for id := range o.running {
		ids = append(ids, id)
	}
	go func() {
		next, _, reloadErr := o.Reload.Reload()
		if reloadErr == nil {
			rev = next
		}
		var current []domain.Issue
		var err error
		if len(ids) > 0 {
			current, err = o.Tracker.IssuesByID(ctx, ids)
		}
		var candidates []domain.Issue
		if err == nil {
			candidates, err = o.Tracker.Candidates(ctx, rev.Config.Tracker)
		}
		select {
		case o.events <- pollResult{token: token, revision: rev, reloadErr: reloadErr, error: err, current: current, candidates: candidates}:
		case <-ctx.Done():
		}
	}()
}
func (o *Orchestrator) applyPoll(ctx context.Context, ev pollResult) {
	if ev.token != o.pollToken {
		return
	}
	o.polling = false
	if ev.reloadErr != nil {
		o.logError(ctx, "workflow_reload_failed", ev.reloadErr, domain.Issue{})
	} else {
		o.revision = ev.revision
	}
	if ev.error != nil {
		o.logError(ctx, "poll_failed", ev.error, domain.Issue{})
		return
	}
	o.reconcile(ctx, ev.current)
	Sort(ev.candidates)
	for _, i := range ev.candidates {
		if o.shuttingDown || len(o.running) >= o.revision.Config.Agent.MaxConcurrent {
			return
		}
		if o.claimed[i.ID] || i.Blocked || !o.stateCapacity(i.State) {
			continue
		}
		o.dispatch(ctx, i, 0, "")
	}
}
func (o *Orchestrator) reconcile(ctx context.Context, xs []domain.Issue) {
	by := map[string]domain.Issue{}
	for _, x := range xs {
		by[x.ID] = x
	}
	for id, r := range o.running {
		x, ok := by[id]
		if !ok {
			o.logError(ctx, "reconcile_issue_missing", errors.New("issue omitted from response"), r.issue)
			continue
		}
		r.issue = x
		if tracker.StateIn(x.State, o.revision.Config.Tracker.TerminalStates) {
			r.reason = cancelTerminal
			r.cleanup = true
			delete(o.retries, id)
			r.cancel()
		} else if !tracker.StateIn(x.State, o.revision.Config.Tracker.ActiveStates) || !tracker.HasLabels(x, o.revision.Config.Tracker.RequiredLabels) || x.Blocked {
			r.reason = cancelIneligible
			delete(o.retries, id)
			r.cancel()
		}
		o.running[id] = r
	}
}
func (o *Orchestrator) dispatch(parent context.Context, i domain.Issue, attempt int, thread string) {
	o.generation++
	key := domain.AttemptKey{IssueID: i.ID, Generation: o.generation, Attempt: attempt}
	ctx, cancel := context.WithCancel(parent)
	revision := o.revision
	o.claimed[i.ID] = true
	delete(o.retries, i.ID)
	o.running[i.ID] = running{key: key, issue: i, cancel: cancel, threadID: thread}
	if o.Logger != nil {
		o.Logger.Info(ctx, "dispatch", "issue_id", i.ID, "issue_identifier", i.Identifier, "attempt", attempt)
	}
	go func() {
		events := make(chan runner.Event, 64)
		forwarded := make(chan struct{})
		go func() {
			defer close(forwarded)
			for ev := range events {
				select {
				case o.events <- ev:
				case <-ctx.Done():
					return
				}
			}
		}()
		res := o.Runner.Run(ctx, runner.Request{Key: key, Issue: i, Revision: revision, ThreadID: thread}, events)
		close(events)
		<-forwarded
		o.events <- workerDone{res}
	}()
}
func (o *Orchestrator) finish(ctx context.Context, res runner.Result) {
	r, ok := o.running[res.Key.IssueID]
	if !ok || r.key != res.Key {
		return
	}
	delete(o.running, res.Key.IssueID)
	delete(o.claimed, res.Key.IssueID)
	if res.AfterRunError != nil {
		o.logError(ctx, "after_run_failed", res.AfterRunError, r.issue)
	}
	if r.reason == cancelTerminal {
		delete(o.retries, r.issue.ID)
		if r.cleanup {
			o.startCleanup(ctx, r.issue)
		}
		return
	}
	if r.reason == cancelIneligible || r.reason == cancelShutdown {
		return
	}
	if res.Err != nil && !Retryable(res.Err) {
		o.logError(ctx, "attempt_blocked", res.Err, r.issue)
		return
	}
	attempt := res.Key.Attempt + 1
	thread := res.Agent.ThreadID
	if thread == "" {
		thread = r.threadID
	}
	o.scheduleRetry(ctx, r.issue, attempt, thread, res.Err)
}
func (o *Orchestrator) scheduleRetry(ctx context.Context, i domain.Issue, attempt int, thread string, err error) {
	o.generation++
	entry := RetryEntry{IssueID: i.ID, Identifier: i.Identifier, ThreadID: thread, Generation: o.generation, Attempt: attempt, DueAt: time.Now().Add(Backoff(attempt, o.revision.Config.Agent.MaxRetryBackoff)), LastError: errorCategory(err)}
	o.retries[i.ID] = entry
	o.claimed[i.ID] = true
	delay := time.Until(entry.DueAt)
	time.AfterFunc(delay, func() {
		select {
		case o.events <- retryDue{entry}:
		case <-ctx.Done():
		}
	})
}
func (o *Orchestrator) startRetryPreflight(ctx context.Context, e RetryEntry) {
	current, ok := o.retries[e.IssueID]
	if !ok || current.Generation != e.Generation || o.shuttingDown {
		return
	}
	go func() {
		xs, err := o.Tracker.IssuesByID(ctx, []string{e.IssueID})
		var issue *domain.Issue
		if len(xs) == 1 {
			issue = &xs[0]
		}
		select {
		case o.events <- retryPreflight{entry: e, issue: issue, err: err}:
		case <-ctx.Done():
		}
	}()
}
func (o *Orchestrator) applyRetryPreflight(ctx context.Context, ev retryPreflight) {
	current, ok := o.retries[ev.entry.IssueID]
	if !ok || current.Generation != ev.entry.Generation {
		return
	}
	if ev.err != nil {
		o.logError(ctx, "retry_preflight_failed", ev.err, domain.Issue{ID: ev.entry.IssueID, Identifier: ev.entry.Identifier})
		o.scheduleRetry(ctx, domain.Issue{ID: ev.entry.IssueID, Identifier: ev.entry.Identifier}, ev.entry.Attempt+1, ev.entry.ThreadID, ev.err)
		return
	}
	if ev.issue == nil {
		delete(o.retries, ev.entry.IssueID)
		delete(o.claimed, ev.entry.IssueID)
		return
	}
	i := *ev.issue
	if tracker.StateIn(i.State, o.revision.Config.Tracker.TerminalStates) {
		delete(o.retries, i.ID)
		delete(o.claimed, i.ID)
		o.startCleanup(ctx, i)
		return
	}
	if !tracker.StateIn(i.State, o.revision.Config.Tracker.ActiveStates) || !tracker.HasLabels(i, o.revision.Config.Tracker.RequiredLabels) || i.Blocked {
		delete(o.retries, i.ID)
		delete(o.claimed, i.ID)
		return
	}
	if len(o.running) >= o.revision.Config.Agent.MaxConcurrent || !o.stateCapacity(i.State) {
		o.scheduleRetry(ctx, i, ev.entry.Attempt, ev.entry.ThreadID, nil)
		return
	}
	o.dispatch(ctx, i, ev.entry.Attempt, ev.entry.ThreadID)
}
func (o *Orchestrator) startCleanup(ctx context.Context, i domain.Issue) {
	rev := o.revision
	go func() {
		err := o.Workspace.Remove(context.WithoutCancel(ctx), i, rev.Config.Hooks)
		select {
		case o.events <- cleanupDone{issue: i, err: err}:
		case <-ctx.Done():
		}
	}()
}
func (o *Orchestrator) onEvent(ctx context.Context, ev runner.Event) {
	r, ok := o.running[ev.Key.IssueID]
	if !ok || r.key != ev.Key {
		return
	}
	if o.Logger != nil {
		o.Logger.Info(ctx, "agent_event", "issue_id", ev.Key.IssueID, "session_id", ev.Agent.SessionID, "kind", ev.Agent.Kind)
	}
}
func (o *Orchestrator) stateCapacity(state string) bool {
	limit, ok := o.revision.Config.Agent.MaxByState[strings.ToLower(strings.TrimSpace(state))]
	if !ok {
		return true
	}
	count := 0
	for _, r := range o.running {
		if strings.EqualFold(strings.TrimSpace(r.issue.State), strings.TrimSpace(state)) {
			count++
		}
	}
	return count < limit
}
func (o *Orchestrator) Snapshot(ctx context.Context) (Snapshot, error) {
	reply := make(chan Snapshot, 1)
	select {
	case o.events <- snapshotReq{reply}:
	case <-ctx.Done():
		return Snapshot{}, ctx.Err()
	}
	select {
	case s := <-reply:
		return s, nil
	case <-ctx.Done():
		return Snapshot{}, ctx.Err()
	}
}
func (o *Orchestrator) snapshot() Snapshot {
	rs := map[string]int{}
	for k, v := range o.retries {
		rs[k] = v.Attempt
	}
	return Snapshot{Running: len(o.running), Claimed: len(o.claimed), Completed: len(o.completed), Retries: rs, ShuttingDown: o.shuttingDown}
}
func (o *Orchestrator) logError(ctx context.Context, event string, err error, i domain.Issue) {
	if o.Logger != nil {
		o.Logger.Error(ctx, event, "issue_id", i.ID, "issue_identifier", i.Identifier, "error", err.Error())
	}
}
func Retryable(err error) bool {
	if err == nil {
		return true
	}
	var e *domain.Error
	if !errors.As(err, &e) {
		return true
	}
	switch e.Category {
	case domain.ErrWorkflow, domain.ErrWorkspace:
		return false
	case domain.ErrAgent:
		op := strings.ToLower(e.Op)
		return !(strings.Contains(op, "input") || strings.Contains(op, "approval") || strings.Contains(op, "unsupported"))
	default:
		return e.Category != domain.ErrCancelled
	}
}
func errorCategory(err error) domain.Category {
	var e *domain.Error
	if errors.As(err, &e) {
		return e.Category
	}
	return domain.ErrAgent
}
func Backoff(attempt int, cap time.Duration) time.Duration {
	d := 10 * time.Second
	for i := 1; i < attempt && d < cap; i++ {
		if d > cap/2 {
			return cap
		}
		d *= 2
	}
	if d > cap {
		return cap
	}
	return d
}
func Sort(xs []domain.Issue) {
	sort.SliceStable(xs, func(i, j int) bool {
		a, b := xs[i], xs[j]
		if a.Priority != nil || b.Priority != nil {
			if a.Priority == nil {
				return false
			}
			if b.Priority == nil {
				return true
			}
			if *a.Priority != *b.Priority {
				return *a.Priority < *b.Priority
			}
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		if a.Identifier != b.Identifier {
			return strings.Compare(a.Identifier, b.Identifier) < 0
		}
		return a.ID < b.ID
	})
}
