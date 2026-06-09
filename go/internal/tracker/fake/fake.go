package fake

import (
	"context"
	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/tracker"
	"github.com/openai/symphony/go/internal/workflow"
	"sync"
)

type Tracker struct {
	mu     sync.Mutex
	Issues []domain.Issue
	Err    error
}

func (f *Tracker) Set(xs []domain.Issue) { f.mu.Lock(); defer f.mu.Unlock(); f.Issues = clone(xs) }
func (f *Tracker) Candidates(ctx context.Context, c workflow.TrackerConfig) ([]domain.Issue, error) {
	return f.filter(ctx, func(i domain.Issue) bool {
		return tracker.StateIn(i.State, c.ActiveStates) && tracker.HasLabels(i, c.RequiredLabels)
	})
}
func (f *Tracker) IssuesByID(ctx context.Context, ids []string) ([]domain.Issue, error) {
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	return f.filter(ctx, func(i domain.Issue) bool { return set[i.ID] })
}
func (f *Tracker) TerminalIssues(ctx context.Context, c workflow.TrackerConfig) ([]domain.Issue, error) {
	return f.filter(ctx, func(i domain.Issue) bool { return tracker.StateIn(i.State, c.TerminalStates) })
}
func (f *Tracker) filter(ctx context.Context, p func(domain.Issue) bool) ([]domain.Issue, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	var out []domain.Issue
	for _, i := range f.Issues {
		if p(i) {
			out = append(out, i.Clone())
		}
	}
	return out, nil
}
func clone(xs []domain.Issue) []domain.Issue {
	out := make([]domain.Issue, len(xs))
	for i, x := range xs {
		out[i] = x.Clone()
	}
	return out
}
