package domain

import "time"

type Label struct{ Name string }

type Issue struct {
	ID, Identifier, Title, Description, State, StateType, URL string
	Priority                                                  *int
	Labels                                                    []Label
	CreatedAt, UpdatedAt                                      time.Time
	Blocked                                                   bool
}

func (i Issue) Clone() Issue { i.Labels = append([]Label(nil), i.Labels...); return i }

type AttemptKey struct {
	IssueID    string
	Generation uint64
	Attempt    int
}

func (k AttemptKey) Valid() bool { return k.IssueID != "" && k.Generation > 0 && k.Attempt >= 0 }

type Usage struct{ InputTokens, OutputTokens, TotalTokens int64 }
type RateLimits map[string]any
