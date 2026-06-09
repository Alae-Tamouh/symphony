package workflow

import (
	"github.com/openai/symphony/go/internal/domain"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadAndRender(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "WORKFLOW.md")
	s := "---\ntracker:\n  kind: fake\npolling:\n  interval_ms: 10\nworkspace:\n  root: ./ws\n---\nWork on {{ issue.identifier }}"
	if e := os.WriteFile(p, []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
	r, e := (Loader{}).Load(p)
	if e != nil {
		t.Fatal(e)
	}
	out, e := Render(r.Prompt, PromptData{Issue: domain.Issue{Identifier: "X-1"}})
	if e != nil || !strings.Contains(out, "X-1") {
		t.Fatal(out, e)
	}
	if !filepath.IsAbs(r.Config.Workspace.Root) {
		t.Fatal()
	}
}
func TestReloaderLastGood(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "WORKFLOW.md")
	os.WriteFile(p, []byte("---\ntracker:\n  kind: fake\n---\nok"), 0600)
	r := Reloader{Loader: Loader{}, Path: p}
	good, _, e := r.Reload()
	if e != nil {
		t.Fatal(e)
	}
	os.WriteFile(p, []byte("---\nbad"), 0600)
	got, changed, e := r.Reload()
	if e == nil || changed || got.ID != good.ID {
		t.Fatal(got, changed, e)
	}
}
func TestBlockListsAndStateLimits(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "WORKFLOW.md")
	s := "---\ntracker:\n  kind: fake\n  required_labels:\n    - ready\n    - go\nagent:\n  max_concurrent_agents_by_state:\n    Todo: 1\n---\nok"
	if e := os.WriteFile(p, []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
	r, e := (Loader{}).Load(p)
	if e != nil {
		t.Fatal(e)
	}
	if len(r.Config.Tracker.RequiredLabels) != 2 || r.Config.Agent.MaxByState["todo"] != 1 {
		t.Fatalf("%+v", r.Config)
	}
}
func TestSharedRepositoryWorkflow(t *testing.T) {
	path := filepath.Join("..", "..", "..", "elixir", "WORKFLOW.md")
	r, err := (Loader{Env: func(k string) string {
		if k == "LINEAR_API_KEY" {
			return "test-key"
		}
		return ""
	}}).Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if r.Config.Codex.ApprovalPolicy != "never" || r.Config.Codex.ThreadSandbox != "workspace-write" {
		t.Fatalf("policy not parsed: %+v", r.Config.Codex)
	}
	first, err := Render(r.Prompt, PromptData{Issue: domain.Issue{Identifier: "SYM-1", Title: "Title", State: "Todo"}})
	if err != nil || strings.Contains(first, "Continuation context:") {
		t.Fatalf("first render: %v\n%s", err, first)
	}
	a := 2
	retry, err := Render(r.Prompt, PromptData{Issue: domain.Issue{Identifier: "SYM-1", Title: "Title", State: "Todo"}, Attempt: &a})
	if err != nil || !strings.Contains(retry, "retry attempt #2") {
		t.Fatalf("retry render: %v\n%s", err, retry)
	}
}
