package integration

import (
	"context"
	"github.com/openai/symphony/go/internal/agent/codex"
	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/orchestrator"
	"github.com/openai/symphony/go/internal/runner"
	tf "github.com/openai/symphony/go/internal/tracker/fake"
	"github.com/openai/symphony/go/internal/workflow"
	"github.com/openai/symphony/go/internal/workspace"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVerticalHarness(t *testing.T) {
	d := t.TempDir()
	script := filepath.Join(d, "fake-app-server.sh")
	transcript := filepath.Join(d, "protocol.log")
	cwdfile := filepath.Join(d, "cwd")
	body := `#!/bin/sh
pwd > "$CWD_FILE"
n=0
while IFS= read -r line; do
 echo "$line" >> "$TRANSCRIPT"
 id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9][0-9]*\).*/\1/p')
 case "$line" in
  *'"method":"initialize"'*) echo "{\"id\":$id,\"result\":{}}";;
  *'"method":"thread/start"'*) echo "{\"id\":$id,\"result\":{\"thread\":{\"id\":\"thread-1\"}}}";;
  *'"method":"turn/start"'*) n=$((n+1)); echo "{\"id\":$id,\"result\":{\"turn\":{\"id\":\"turn-$n\"}}}"; echo '{"method":"turn/completed","params":{"turn":{"status":"completed"}}}';;
 esac
done
`
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	wf := filepath.Join(d, "WORKFLOW.md")
	text := "---\ntracker:\n  kind: fake\npolling:\n  interval_ms: 10\nworkspace:\n  root: ./ws\nhooks:\n  timeout_ms: 1000\nagent:\n  max_concurrent_agents: 1\n  max_turns: 2\n  max_retry_backoff_ms: 20000\ncodex:\n  command: TRANSCRIPT=" + transcript + " CWD_FILE=" + cwdfile + " " + script + "\n  read_timeout_ms: 1000\n  turn_timeout_ms: 1000\n  stall_timeout_ms: 1000\n---\nWork on {{ issue.identifier }}"
	if err := os.WriteFile(wf, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	tr := &tf.Tracker{Issues: []domain.Issue{{ID: "1", Identifier: "X-1", Title: "test", State: "Todo"}}}
	reload := &workflow.Reloader{Loader: workflow.Loader{}, Path: wf}
	rev, _, err := reload.Reload()
	if err != nil {
		t.Fatal(err)
	}
	ws, _ := workspace.New(rev.Config.Workspace.Root, nil)
	run := &runner.Runner{Workspace: ws, Agent: &codex.Client{Grace: 50 * time.Millisecond, ReapTimeout: time.Second}}
	o := &orchestrator.Orchestrator{Tracker: tr, Runner: run, Workspace: ws, Reload: reload, ShutdownGrace: time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err = o.Run(ctx); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(transcript)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(b), `"method":"turn/start"`) != 2 || !strings.Contains(string(b), "X-1") {
		t.Fatalf("protocol evidence: %s", b)
	}
	cwd, _ := os.ReadFile(cwdfile)
	want := filepath.Join(rev.Config.Workspace.Root, "X-1")
	if strings.TrimSpace(string(cwd)) != want {
		t.Fatalf("cwd=%q want=%q", cwd, want)
	}
	if _, err = os.Stat(filepath.Join(want, ".symphony-prepared")); err != nil {
		t.Fatal(err)
	}
}
