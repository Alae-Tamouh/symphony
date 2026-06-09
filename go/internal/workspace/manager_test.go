package workspace

import (
	"context"
	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/workflow"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkspaceLifecycle(t *testing.T) {
	root := t.TempDir()
	m, e := New(root, nil)
	if e != nil {
		t.Fatal(e)
	}
	is := domain.Issue{ID: "1", Identifier: "A/1"}
	h := workflow.HooksConfig{AfterCreate: "echo ok > created", Timeout: time.Second}
	i, e := m.Prepare(context.Background(), is, h)
	if e != nil || !i.CreatedNow {
		t.Fatal(i, e)
	}
	if _, e = os.Stat(filepath.Join(i.Path, "created")); e != nil {
		t.Fatal(e)
	}
	if e = m.Remove(context.Background(), is, h); e != nil {
		t.Fatal(e)
	}
}
func TestSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	m, _ := New(root, nil)
	os.Symlink(outside, filepath.Join(root, "X-1"))
	_, e := m.Prepare(context.Background(), domain.Issue{ID: "1", Identifier: "X-1"}, workflow.HooksConfig{})
	if e == nil {
		t.Fatal("escape accepted")
	}
}
func TestAfterCreateFailureRemovesWorkspace(t *testing.T) {
	root := t.TempDir()
	m, _ := New(root, nil)
	issue := domain.Issue{ID: "1", Identifier: "X-1"}
	_, err := m.Prepare(context.Background(), issue, workflow.HooksConfig{AfterCreate: "exit 9", Timeout: time.Second})
	if err == nil {
		t.Fatal("expected failure")
	}
	if _, err = os.Stat(filepath.Join(root, "X-1")); !os.IsNotExist(err) {
		t.Fatalf("partial workspace retained: %v", err)
	}
}
func TestOwnershipCollisionAndIdempotentRemoval(t *testing.T) {
	root := t.TempDir()
	m, _ := New(root, nil)
	a := domain.Issue{ID: "1", Identifier: "A/B"}
	b := domain.Issue{ID: "2", Identifier: "A_B"}
	if _, err := m.Prepare(context.Background(), a, workflow.HooksConfig{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Prepare(context.Background(), b, workflow.HooksConfig{}); err == nil {
		t.Fatal("collision accepted")
	}
	if err := m.Remove(context.Background(), a, workflow.HooksConfig{}); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove(context.Background(), a, workflow.HooksConfig{}); err != nil {
		t.Fatal(err)
	}
}

func TestFilesystemRootRefused(t *testing.T) {
	if _, err := New(string(filepath.Separator), nil); err == nil {
		t.Fatal("filesystem root accepted as workspace root")
	}
}

func TestExistingIncompleteWorkspaceRefused(t *testing.T) {
	root := t.TempDir()
	issue := domain.Issue{ID: "1", Identifier: "X-1"}
	path := filepath.Join(root, issue.Identifier)
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, ".symphony-owner"), []byte(issue.ID), 0600); err != nil {
		t.Fatal(err)
	}
	m, _ := New(root, nil)
	if _, err := m.Prepare(context.Background(), issue, workflow.HooksConfig{}); err == nil {
		t.Fatal("incomplete workspace accepted")
	}
}
