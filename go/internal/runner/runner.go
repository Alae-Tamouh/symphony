package runner

import (
	"context"
	"github.com/openai/symphony/go/internal/agent"
	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/workflow"
	"github.com/openai/symphony/go/internal/workspace"
)

type Request struct {
	Key      domain.AttemptKey
	Issue    domain.Issue
	Revision workflow.Revision
	ThreadID string
}
type Event struct {
	Key   domain.AttemptKey
	Agent agent.Event
}
type Result struct {
	Key                domain.AttemptKey
	Agent              agent.Result
	Workspace          workspace.Info
	Err, AfterRunError error
}
type Runner struct {
	Workspace *workspace.Manager
	Agent     agent.Client
}

func (r *Runner) Run(ctx context.Context, req Request, sink chan<- Event) (res Result) {
	res.Key = req.Key
	info, e := r.Workspace.Prepare(ctx, req.Issue, req.Revision.Config.Hooks)
	res.Workspace = info
	if e != nil {
		res.Err = e
		return
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), req.Revision.Config.Hooks.Timeout)
		defer cancel()
		res.AfterRunError = r.Workspace.AfterRun(cleanup, info, req.Issue, req.Revision.Config.Hooks)
	}()
	if e = r.Workspace.BeforeRun(ctx, info, req.Issue, req.Revision.Config.Hooks); e != nil {
		res.Err = e
		return
	}
	attempt := req.Key.Attempt
	var attemptPtr *int
	if attempt > 0 {
		attemptPtr = &attempt
	}
	prompt, e := workflow.Render(req.Revision.Prompt, workflow.PromptData{Issue: req.Issue, Attempt: attemptPtr})
	if e != nil {
		res.Err = e
		return
	}
	if req.ThreadID != "" {
		prompt = workflow.Continuation(attempt)
	}
	events := make(chan agent.Event, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range events {
			select {
			case sink <- Event{Key: req.Key, Agent: ev}:
			case <-ctx.Done():
				return
			}
		}
	}()
	res.Agent, res.Err = r.Agent.Run(ctx, agent.Request{Workspace: info.Path, Prompt: prompt, ThreadID: req.ThreadID, Issue: req.Issue, Config: req.Revision.Config.Codex, MaxTurns: req.Revision.Config.Agent.MaxTurns}, events)
	close(events)
	<-done
	return
}
