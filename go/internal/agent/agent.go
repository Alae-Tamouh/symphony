package agent

import (
	"context"
	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/workflow"
)

type Request struct {
	Workspace, Prompt, ThreadID string
	Issue                       domain.Issue
	Config                      workflow.CodexConfig
	MaxTurns                    int
}
type Event struct {
	Kind, SessionID, ThreadID, TurnID, Message string
	Usage                                      domain.Usage
	RateLimits                                 domain.RateLimits
}
type Outcome string

const (
	OutcomeCompleted Outcome = "completed"
	OutcomeTurnLimit Outcome = "turn_limit"
	OutcomeFailed    Outcome = "failed"
)

type Result struct {
	ThreadID, TurnID, SessionID string
	Turns                       int
	Outcome                     Outcome
}
type Client interface {
	Run(context.Context, Request, chan<- Event) (Result, error)
}
