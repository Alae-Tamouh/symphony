package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"github.com/openai/symphony/go/internal/agent"
	"github.com/openai/symphony/go/internal/workflow"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProtocol(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "fake.sh")
	script := `#!/bin/sh
while IFS= read -r line; do
 case "$line" in
  *'"method":"initialize"'*) echo '{"id":1,"result":{}}';;
  *'"method":"thread/start"'*) echo '{"id":2,"result":{"thread":{"id":"thr"}}}';;
  *'"method":"turn/start"'*) echo '{"id":3,"result":{"turn":{"id":"turn"}}}'; echo '{"method":"turn/completed","params":{"turn":{"status":"completed"}}}';;
 esac
done
`
	if e := os.WriteFile(p, []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	c := &Client{Grace: time.Millisecond * 50}
	res, e := c.Run(context.Background(), agent.Request{Workspace: d, Prompt: "hi", Config: workflow.CodexConfig{Command: p, ReadTimeout: time.Second, TurnTimeout: time.Second}}, make(chan agent.Event, 10))
	if e != nil || res.SessionID != "thr-turn" {
		t.Fatal(res, e)
	}
}
func TestMultiTurnAndInterleavedNotification(t *testing.T) {
	d := t.TempDir()
	transcript := filepath.Join(d, "transcript")
	p := filepath.Join(d, "fake.sh")
	script := `#!/bin/sh
n=0
while IFS= read -r line; do
 echo "$line" >> "$TRANSCRIPT"
 id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9][0-9]*\).*/\1/p')
 case "$line" in
  *'"method":"initialize"'*) echo '{"method":"server/ready","params":{}}'; echo "{\"id\":$id,\"result\":{}}";;
  *'"method":"thread/start"'*) echo "{\"id\":$id,\"result\":{\"thread\":{\"id\":\"thr\"}}}";;
  *'"method":"turn/start"'*) n=$((n+1)); echo "{\"id\":$id,\"result\":{\"turn\":{\"id\":\"turn$n\"}}}"; echo '{"method":"turn/completed","params":{"turn":{"status":"completed"}}}';;
 esac
done
`
	if err := os.WriteFile(p, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	c := &Client{Grace: 50 * time.Millisecond}
	events := make(chan agent.Event, 20)
	res, err := c.Run(context.Background(), agent.Request{Workspace: d, Prompt: "original", MaxTurns: 3, Config: workflow.CodexConfig{Command: "TRANSCRIPT=" + transcript + " " + p, ReadTimeout: time.Second, TurnTimeout: time.Second, StallTimeout: time.Second, ApprovalPolicy: "never", ThreadSandbox: "workspace-write", TurnSandboxPolicy: map[string]any{"type": "workspaceWrite"}}}, events)
	if err != nil {
		t.Fatal(err)
	}
	if res.Turns != 3 || res.Outcome != agent.OutcomeTurnLimit || res.TurnID != "turn3" {
		t.Fatalf("%+v", res)
	}
	b, _ := os.ReadFile(transcript)
	if strings.Count(string(b), `"method":"turn/start"`) != 3 || !strings.Contains(string(b), "continuation turn 2") {
		t.Fatalf("transcript: %s", b)
	}
}
func TestTransportRoutesConcurrentResponses(t *testing.T) {
	serverR, clientW := io.Pipe()
	clientR, serverW := io.Pipe()
	tr := newTransport(clientW, clientR)
	defer clientW.Close()
	defer serverW.Close()
	go func() {
		sc := bufio.NewScanner(serverR)
		var ids []int64
		for sc.Scan() {
			var m map[string]any
			_ = json.Unmarshal(sc.Bytes(), &m)
			ids = append(ids, int64(m["id"].(float64)))
			if len(ids) == 2 {
				fmt.Fprintf(serverW, "{\"id\":%d,\"result\":{\"v\":2}}\n", ids[1])
				fmt.Fprintf(serverW, "{\"id\":%d,\"result\":{\"v\":1}}\n", ids[0])
				return
			}
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	errs := make(chan error, 2)
	go func() { _, e := tr.call(ctx, time.Second, "one", nil); errs <- e }()
	go func() { _, e := tr.call(ctx, time.Second, "two", nil); errs <- e }()
	for range 2 {
		if e := <-errs; e != nil {
			t.Fatal(e)
		}
	}
}
func TestStallTimeout(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "stall.sh")
	script := `#!/bin/sh
while IFS= read -r line; do
 id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9][0-9]*\).*/\1/p')
 case "$line" in
  *'"method":"initialize"'*) echo "{\"id\":$id,\"result\":{}}";;
  *'"method":"thread/start"'*) echo "{\"id\":$id,\"result\":{\"thread\":{\"id\":\"thr\"}}}";;
  *'"method":"turn/start"'*) echo "{\"id\":$id,\"result\":{\"turn\":{\"id\":\"turn\"}}}";;
 esac
done`
	_ = os.WriteFile(p, []byte(script), 0700)
	_, err := (&Client{Grace: 20 * time.Millisecond}).Run(context.Background(), agent.Request{Workspace: d, Prompt: "x", MaxTurns: 1, Config: workflow.CodexConfig{Command: p, ReadTimeout: time.Second, TurnTimeout: time.Second, StallTimeout: 30 * time.Millisecond}}, make(chan agent.Event, 10))
	if err == nil || !strings.Contains(err.Error(), "stall") {
		t.Fatalf("expected stall, got %v", err)
	}
}

func TestMalformedFrameFailsClosed(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "malformed.sh")
	script := `#!/bin/sh
while IFS= read -r line; do
 case "$line" in
  *'"method":"initialize"'*) echo '{not-json';;
 esac
done`
	if err := os.WriteFile(p, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	_, err := (&Client{Grace: 20 * time.Millisecond}).Run(context.Background(), agent.Request{Workspace: d, Prompt: "x", Config: workflow.CodexConfig{Command: p, ReadTimeout: time.Second}}, nil)
	if err == nil {
		t.Fatal("malformed protocol frame accepted")
	}
}

func TestInteractiveApprovalRequestFailsClosed(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "approval.sh")
	script := `#!/bin/sh
while IFS= read -r line; do
 id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9][0-9]*\).*/\1/p')
 case "$line" in
  *'"method":"initialize"'*) echo "{\"id\":$id,\"result\":{}}";;
  *'"method":"thread/start"'*) echo "{\"id\":$id,\"result\":{\"thread\":{\"id\":\"thr\"}}}";;
  *'"method":"turn/start"'*) echo "{\"id\":$id,\"result\":{\"turn\":{\"id\":\"turn\"}}}"; echo '{"id":99,"method":"item/commandExecution/requestApproval","params":{}}';;
 esac
done`
	if err := os.WriteFile(p, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	_, err := (&Client{Grace: 20 * time.Millisecond}).Run(context.Background(), agent.Request{Workspace: d, Prompt: "x", MaxTurns: 1, Config: workflow.CodexConfig{Command: p, ReadTimeout: time.Second, TurnTimeout: time.Second}}, nil)
	if err == nil || !strings.Contains(err.Error(), "approval denied") {
		t.Fatalf("interactive approval did not fail closed: %v", err)
	}
}

func TestOversizedFrameFailsClosed(t *testing.T) {
	tr := newTransport(io.Discard, strings.NewReader(strings.Repeat("x", maxFrame+1)+"\n"))
	select {
	case <-tr.done:
		if tr.closeErr == nil {
			t.Fatal("oversized frame closed without an error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("oversized frame did not terminate transport")
	}
}
