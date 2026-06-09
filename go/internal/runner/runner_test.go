package runner

import (
	"context"
	"errors"
	"github.com/openai/symphony/go/internal/agent"
	af "github.com/openai/symphony/go/internal/agent/fake"
	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/workflow"
	"github.com/openai/symphony/go/internal/workspace"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPipeline(t *testing.T) {
	m, _ := workspace.New(t.TempDir(), nil)
	r := Runner{Workspace: m, Agent: &af.Client{}}
	rev := workflow.Revision{Prompt: "Do {{ issue.identifier }}", Config: workflow.Defaults()}
	rev.Config.Tracker.Kind = "fake"
	rev.Config.Hooks.Timeout = time.Second
	res := r.Run(context.Background(), Request{Key: domain.AttemptKey{IssueID: "1", Generation: 1}, Issue: domain.Issue{ID: "1", Identifier: "X-1"}, Revision: rev}, make(chan Event, 10))
	if res.Err != nil {
		t.Fatal(res.Err)
	}
}

type failingAgent struct{}

func (failingAgent) Run(context.Context, agent.Request, chan<- agent.Event) (agent.Result, error) {
	return agent.Result{}, errors.New("agent failed")
}
func TestAfterRunOnPromptFailure(t *testing.T) {
	m, _ := workspace.New(t.TempDir(), nil)
	rev := workflow.Revision{Prompt: "{{ missing }}", Config: workflow.Defaults()}
	rev.Config.Tracker.Kind = "fake"
	rev.Config.Hooks.AfterRun = "echo ran > after"
	r := Runner{Workspace: m, Agent: failingAgent{}}
	res := r.Run(context.Background(), Request{Key: domain.AttemptKey{IssueID: "1", Generation: 1}, Issue: domain.Issue{ID: "1", Identifier: "X-1"}, Revision: rev}, make(chan Event, 1))
	if res.Err == nil {
		t.Fatal("expected prompt error")
	}
	if _, err := os.Stat(filepath.Join(res.Workspace.Path, "after")); err != nil {
		t.Fatal("after_run not executed", err)
	}
}
