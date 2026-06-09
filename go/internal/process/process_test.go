package process

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRunAndTimeout(t *testing.T) {
	r, e := Run(context.Background(), Spec{Name: "sh", Args: []string{"-c", "echo ok; echo err >&2"}}, 100)
	if e != nil || !strings.Contains(r.Stdout, "ok") || !strings.Contains(r.Stderr, "err") {
		t.Fatal(r, e)
	}
	_, e = Run(context.Background(), Spec{Name: "sh", Args: []string{"-c", "sleep 10"}, Timeout: 20 * time.Millisecond, Grace: 20 * time.Millisecond}, 10)
	if e == nil {
		t.Fatal("timeout expected")
	}
}
func TestOutputIsBounded(t *testing.T) {
	r, _ := Run(context.Background(), Spec{Name: "sh", Args: []string{"-c", "printf 1234567890"}}, 4)
	if !strings.Contains(r.Stdout, "7890") || !strings.Contains(r.Stdout, "truncated") {
		t.Fatalf("%q", r.Stdout)
	}
}
