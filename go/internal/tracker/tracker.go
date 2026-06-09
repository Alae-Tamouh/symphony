package tracker

import (
	"context"
	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/workflow"
	"strings"
)

type Tracker interface {
	Candidates(context.Context, workflow.TrackerConfig) ([]domain.Issue, error)
	IssuesByID(context.Context, []string) ([]domain.Issue, error)
	TerminalIssues(context.Context, workflow.TrackerConfig) ([]domain.Issue, error)
}

func HasLabels(i domain.Issue, required []string) bool {
	set := map[string]bool{}
	for _, l := range i.Labels {
		set[normalize(l.Name)] = true
	}
	for _, r := range required {
		if r == "" || !set[normalize(r)] {
			return false
		}
	}
	return true
}
func StateIn(s string, states []string) bool {
	n := normalize(s)
	for _, x := range states {
		if normalize(x) == n {
			return true
		}
	}
	return false
}
func normalize(s string) string {
	s = strings.TrimSpace(s)
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
