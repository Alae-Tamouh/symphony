package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRunFakeWorkflow(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "WORKFLOW.md")
	s := "---\ntracker:\n  kind: fake\npolling:\n  interval_ms: 5\nworkspace:\n  root: ./ws\n---\nhello"
	if e := os.WriteFile(p, []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if e := Run(ctx, []string{p}); e != nil {
		t.Fatal(e)
	}
}
func TestUsage(t *testing.T) {
	if Run(context.Background(), []string{"a", "b"}) == nil {
		t.Fatal("usage error expected")
	}
}
