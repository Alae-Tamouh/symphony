package linear

import (
	"context"
	"github.com/openai/symphony/go/internal/workflow"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCandidates(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "key" {
			t.Error("auth")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":{"issues":{"nodes":[{"id":"1","identifier":"X-1","title":"x","state":{"name":"Todo","type":"started"},"labels":{"nodes":[{"name":"go"}]}}]}}}`))
	}))
	defer s.Close()
	c := New(s.URL, "key")
	xs, e := c.Candidates(context.Background(), workflow.TrackerConfig{ProjectSlug: "p", ActiveStates: []string{"Todo"}, RequiredLabels: []string{"GO"}})
	if e != nil || len(xs) != 1 {
		t.Fatal(xs, e)
	}
}
func TestPagination(t *testing.T) {
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Write([]byte(`{"data":{"issues":{"nodes":[{"id":"1","identifier":"X-1","state":{"name":"Todo"},"labels":{"nodes":[]}}],"pageInfo":{"hasNextPage":true,"endCursor":"next"}}}}`))
			return
		}
		w.Write([]byte(`{"data":{"issues":{"nodes":[{"id":"2","identifier":"X-2","state":{"name":"Todo"},"labels":{"nodes":[]}}],"pageInfo":{"hasNextPage":false,"endCursor":null}}}}`))
	}))
	defer s.Close()
	c := New(s.URL, "key")
	xs, e := c.Candidates(context.Background(), workflow.TrackerConfig{ProjectSlug: "p", ActiveStates: []string{"Todo"}})
	if e != nil || len(xs) != 2 || calls != 2 {
		t.Fatal(xs, calls, e)
	}
}
