package orchestrator

import (
	"context"
	"errors"
	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/runner"
	tf "github.com/openai/symphony/go/internal/tracker/fake"
	"github.com/openai/symphony/go/internal/workflow"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type hangingRunner struct {
	started chan struct{}
	exited  chan struct{}
	mu      sync.Mutex
	calls   int
}

func (h *hangingRunner) Run(ctx context.Context, r runner.Request, _ chan<- runner.Event) runner.Result {
	h.mu.Lock()
	h.calls++
	if h.calls == 1 {
		close(h.started)
	}
	h.mu.Unlock()
	<-ctx.Done()
	closeOnce(h.exited)
	return runner.Result{Key: r.Key, Err: ctx.Err()}
}
func closeOnce(ch chan struct{}) {
	select {
	case <-ch:
	default:
		close(ch)
	}
}

type recordingCleaner struct {
	runnerExited <-chan struct{}
	cleaned      chan bool
}

func (c *recordingCleaner) Remove(context.Context, domain.Issue, workflow.HooksConfig) error {
	select {
	case <-c.runnerExited:
		c.cleaned <- true
	default:
		c.cleaned <- false
	}
	return nil
}
func testWorkflow(t *testing.T) string {
	p := filepath.Join(t.TempDir(), "WORKFLOW.md")
	s := "---\ntracker:\n  kind: fake\npolling:\n  interval_ms: 5\nworkspace:\n  root: ./ws\nagent:\n  max_concurrent_agents: 1\n  max_retry_backoff_ms: 20\ncodex:\n  command: fake\n---\n{{ issue.identifier }}"
	if err := os.WriteFile(p, []byte(s), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestTerminalCancellationWaitsThenCleansWithoutRetry(t *testing.T) {
	issue := domain.Issue{ID: "1", Identifier: "X-1", State: "Todo"}
	tr := &tf.Tracker{Issues: []domain.Issue{issue}}
	hr := &hangingRunner{started: make(chan struct{}), exited: make(chan struct{})}
	cl := &recordingCleaner{runnerExited: hr.exited, cleaned: make(chan bool, 1)}
	o := &Orchestrator{Tracker: tr, Runner: hr, Workspace: cl, Reload: &workflow.Reloader{Loader: workflow.Loader{}, Path: testWorkflow(t)}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- o.Run(ctx) }()
	select {
	case <-hr.started:
	case <-time.After(time.Second):
		t.Fatal("not started")
	}
	issue.State = "Done"
	tr.Set([]domain.Issue{issue})
	select {
	case after := <-cl.cleaned:
		if !after {
			t.Fatal("cleanup before worker exit")
		}
	case <-time.After(time.Second):
		t.Fatal("not cleaned")
	}
	time.Sleep(50 * time.Millisecond)
	hr.mu.Lock()
	calls := hr.calls
	hr.mu.Unlock()
	if calls != 1 {
		t.Fatalf("retried terminal issue: %d", calls)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
func TestRetryableClassification(t *testing.T) {
	if Retryable(domain.Wrap(domain.ErrWorkflow, "template", errors.New("bad"))) {
		t.Fatal("workflow error retried")
	}
	if !Retryable(domain.Wrap(domain.ErrProcess, "exit", errors.New("boom"))) {
		t.Fatal("process error not retried")
	}
}
func TestLabelRemovalCancelsWithoutCleanup(t *testing.T) {
	issue := domain.Issue{ID: "1", Identifier: "X-1", State: "Todo", Labels: []domain.Label{{Name: "run"}}}
	tr := &tf.Tracker{Issues: []domain.Issue{issue}}
	hr := &hangingRunner{started: make(chan struct{}), exited: make(chan struct{})}
	cl := &recordingCleaner{runnerExited: hr.exited, cleaned: make(chan bool, 1)}
	path := testWorkflow(t)
	b, _ := os.ReadFile(path)
	b = []byte(strings.Replace(string(b), "kind: fake", "kind: fake\n  required_labels: [run]", 1))
	_ = os.WriteFile(path, b, 0600)
	o := &Orchestrator{Tracker: tr, Runner: hr, Workspace: cl, Reload: &workflow.Reloader{Loader: workflow.Loader{}, Path: path}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- o.Run(ctx) }()
	select {
	case <-hr.started:
	case <-time.After(time.Second):
		t.Fatal("not started")
	}
	issue.Labels = nil
	tr.Set([]domain.Issue{issue})
	select {
	case <-hr.exited:
	case <-time.After(time.Second):
		t.Fatal("not cancelled")
	}
	select {
	case <-cl.cleaned:
		t.Fatal("workspace cleaned for label removal")
	case <-time.After(30 * time.Millisecond):
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestShutdownWaitsForActiveRunnerExit(t *testing.T) {
	issue := domain.Issue{ID: "1", Identifier: "X-1", State: "Todo"}
	tr := &tf.Tracker{Issues: []domain.Issue{issue}}
	hr := &hangingRunner{started: make(chan struct{}), exited: make(chan struct{})}
	cl := &recordingCleaner{runnerExited: hr.exited, cleaned: make(chan bool, 1)}
	o := &Orchestrator{Tracker: tr, Runner: hr, Workspace: cl, Reload: &workflow.Reloader{Loader: workflow.Loader{}, Path: testWorkflow(t)}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- o.Run(ctx) }()
	select {
	case <-hr.started:
	case <-time.After(time.Second):
		t.Fatal("runner did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-hr.exited:
		default:
			t.Fatal("orchestrator returned before runner exit")
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown did not complete")
	}
}
