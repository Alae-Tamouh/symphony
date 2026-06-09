package linear

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/tracker"
	"github.com/openai/symphony/go/internal/workflow"
)

type Client struct {
	HTTP             *http.Client
	Endpoint, APIKey string
	MaxBody          int64
}
type envelope struct {
	Data struct {
		Issues struct {
			Nodes    []issueNode `json:"nodes"`
			PageInfo struct {
				HasNextPage bool   `json:"hasNextPage"`
				EndCursor   string `json:"endCursor"`
			} `json:"pageInfo"`
		} `json:"issues"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}
type issueNode struct {
	ID, Identifier, Title, Description, URL string
	Priority                                *int
	CreatedAt, UpdatedAt                    time.Time
	State                                   struct{ Name, Type string }
	Labels                                  struct{ Nodes []struct{ Name string } }
}

const query = `query Issues($filter: IssueFilter, $after: String) { issues(filter: $filter, first: 100, after: $after) { nodes { id identifier title description url priority createdAt updatedAt state { name type } labels { nodes { name } } } pageInfo { hasNextPage endCursor } } }`

func New(endpoint, key string) *Client {
	return &Client{HTTP: &http.Client{Timeout: 30 * time.Second}, Endpoint: endpoint, APIKey: key, MaxBody: 8 << 20}
}
func (c *Client) Candidates(ctx context.Context, cfg workflow.TrackerConfig) ([]domain.Issue, error) {
	xs, e := c.fetch(ctx, map[string]any{"project": map[string]any{"slug": map[string]any{"eq": cfg.ProjectSlug}}, "state": map[string]any{"name": map[string]any{"in": cfg.ActiveStates}}})
	if e != nil {
		return nil, e
	}
	return filter(xs, func(i domain.Issue) bool {
		return tracker.StateIn(i.State, cfg.ActiveStates) && tracker.HasLabels(i, cfg.RequiredLabels)
	}), nil
}
func (c *Client) IssuesByID(ctx context.Context, ids []string) ([]domain.Issue, error) {
	return c.fetch(ctx, map[string]any{"id": map[string]any{"in": ids}})
}
func (c *Client) TerminalIssues(ctx context.Context, cfg workflow.TrackerConfig) ([]domain.Issue, error) {
	xs, e := c.fetch(ctx, map[string]any{"project": map[string]any{"slug": map[string]any{"eq": cfg.ProjectSlug}}, "state": map[string]any{"name": map[string]any{"in": cfg.TerminalStates}}})
	if e != nil {
		return nil, e
	}
	return filter(xs, func(i domain.Issue) bool { return tracker.StateIn(i.State, cfg.TerminalStates) }), nil
}
func (c *Client) fetch(ctx context.Context, filter map[string]any) ([]domain.Issue, error) {
	var out []domain.Issue
	var after any
	for page := 0; page < 100; page++ {
		body, _ := json.Marshal(map[string]any{"query": query, "variables": map[string]any{"filter": filter, "after": after}})
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
		if e != nil {
			return nil, domain.Wrap(domain.ErrTracker, "request", e)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", c.APIKey)
		resp, e := c.HTTP.Do(req)
		if e != nil {
			return nil, domain.Wrap(domain.ErrTracker, "transport", e)
		}
		b, readErr := io.ReadAll(io.LimitReader(resp.Body, c.MaxBody+1))
		resp.Body.Close()
		if readErr != nil {
			return nil, domain.Wrap(domain.ErrTracker, "read", readErr)
		}
		if int64(len(b)) > c.MaxBody {
			return nil, domain.Wrap(domain.ErrTracker, "response", fmt.Errorf("body too large"))
		}
		if resp.StatusCode/100 != 2 {
			return nil, domain.Wrap(domain.ErrTracker, "http", fmt.Errorf("status %d", resp.StatusCode))
		}
		var env envelope
		if e = json.Unmarshal(b, &env); e != nil {
			return nil, domain.Wrap(domain.ErrTracker, "decode", e)
		}
		if len(env.Errors) > 0 {
			return nil, domain.Wrap(domain.ErrTracker, "graphql", fmt.Errorf("%s", env.Errors[0].Message))
		}
		for _, n := range env.Data.Issues.Nodes {
			i := domain.Issue{ID: n.ID, Identifier: n.Identifier, Title: n.Title, Description: n.Description, State: n.State.Name, StateType: n.State.Type, URL: n.URL, Priority: n.Priority, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt}
			for _, l := range n.Labels.Nodes {
				i.Labels = append(i.Labels, domain.Label{Name: l.Name})
			}
			if i.ID != "" && i.Identifier != "" {
				out = append(out, i)
			}
		}
		if !env.Data.Issues.PageInfo.HasNextPage {
			return out, nil
		}
		if env.Data.Issues.PageInfo.EndCursor == "" {
			return nil, domain.Wrap(domain.ErrTracker, "pagination", fmt.Errorf("missing end cursor"))
		}
		after = env.Data.Issues.PageInfo.EndCursor
	}
	return nil, domain.Wrap(domain.ErrTracker, "pagination", fmt.Errorf("page limit exceeded"))
}
func filter(xs []domain.Issue, p func(domain.Issue) bool) []domain.Issue {
	var out []domain.Issue
	for _, x := range xs {
		if p(x) {
			out = append(out, x)
		}
	}
	return out
}
