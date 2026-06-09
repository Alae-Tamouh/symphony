package fake

import (
	"context"
	"github.com/openai/symphony/go/internal/agent"
	"time"
)

type Client struct {
	Delay time.Duration
	Err   error
	Calls chan agent.Request
}

func (c *Client) Run(ctx context.Context, r agent.Request, s chan<- agent.Event) (agent.Result, error) {
	if c.Calls != nil {
		select {
		case c.Calls <- r:
		default:
		}
	}
	if c.Delay > 0 {
		select {
		case <-ctx.Done():
			return agent.Result{}, ctx.Err()
		case <-time.After(c.Delay):
		}
	}
	if c.Err != nil {
		return agent.Result{}, c.Err
	}
	res := agent.Result{ThreadID: "fake-thread", TurnID: "fake-turn", SessionID: "fake-thread-fake-turn", Turns: 1}
	if s != nil {
		s <- agent.Event{Kind: "session_started", ThreadID: res.ThreadID, TurnID: res.TurnID, SessionID: res.SessionID}
		s <- agent.Event{Kind: "completed", SessionID: res.SessionID}
	}
	return res, nil
}
