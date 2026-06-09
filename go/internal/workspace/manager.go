package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/observability"
	proc "github.com/openai/symphony/go/internal/process"
	"github.com/openai/symphony/go/internal/workflow"
)

var unsafeKey = regexp.MustCompile(`[^A-Za-z0-9._-]`)

type Info struct {
	Path       string
	CreatedNow bool
}
type Manager struct {
	Root        string
	Logger      *observability.Logger
	OutputLimit int
	Grace       time.Duration
}

func Sanitize(s string) (string, error) {
	s = unsafeKey.ReplaceAllString(s, "_")
	if s == "" || s == "." || s == ".." {
		return "", domain.Wrap(domain.ErrWorkspace, "key", fmt.Errorf("unsafe identifier"))
	}
	return s, nil
}
func New(root string, l *observability.Logger) (*Manager, error) {
	a, e := filepath.Abs(root)
	if e != nil {
		return nil, e
	}
	if a == string(filepath.Separator) {
		return nil, domain.Wrap(domain.ErrWorkspace, "root", fmt.Errorf("filesystem root refused"))
	}
	return &Manager{Root: a, Logger: l, OutputLimit: 64 << 10, Grace: 2 * time.Second}, nil
}
func (m *Manager) path(issue domain.Issue) (string, error) {
	key, e := Sanitize(issue.Identifier)
	if e != nil {
		return "", e
	}
	return m.validate(filepath.Join(m.Root, key), false)
}
func (m *Manager) validate(candidate string, allowMissing bool) (string, error) {
	root, e := filepath.Abs(m.Root)
	if e != nil {
		return "", e
	}
	cand, e := filepath.Abs(candidate)
	if e != nil {
		return "", e
	}
	rel, e := filepath.Rel(root, cand)
	if e != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", domain.Wrap(domain.ErrWorkspace, "containment", fmt.Errorf("path outside root"))
	}
	cr := root
	if x, e := filepath.EvalSymlinks(root); e == nil {
		cr = x
	}
	cc := cand
	if x, e := filepath.EvalSymlinks(cand); e == nil {
		cc = x
	} else if !allowMissing && !os.IsNotExist(e) {
		return "", e
	}
	rel, e = filepath.Rel(cr, cc)
	if e != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", domain.Wrap(domain.ErrWorkspace, "symlink containment", fmt.Errorf("path outside root"))
	}
	return cand, nil
}
func (m *Manager) Prepare(ctx context.Context, issue domain.Issue, h workflow.HooksConfig) (Info, error) {
	if e := os.MkdirAll(m.Root, 0700); e != nil {
		return Info{}, e
	}
	p, e := m.path(issue)
	if e != nil {
		return Info{}, e
	}
	_, stat := os.Lstat(p)
	created := os.IsNotExist(stat)
	if created {
		if e = os.Mkdir(p, 0700); e != nil {
			return Info{}, e
		}
		if e = os.WriteFile(filepath.Join(p, ".symphony-owner"), []byte(issue.ID), 0600); e != nil {
			return Info{}, e
		}
	} else if stat != nil {
		return Info{}, stat
	}
	owner, e := os.ReadFile(filepath.Join(p, ".symphony-owner"))
	if e != nil || string(owner) != issue.ID {
		return Info{}, domain.Wrap(domain.ErrWorkspace, "ownership", fmt.Errorf("workspace collision"))
	}
	info := Info{p, created}
	prepared := filepath.Join(p, ".symphony-prepared")
	if created {
		if h.AfterCreate != "" {
			if e = m.hook(ctx, "after_create", h.AfterCreate, h.Timeout, info, issue); e != nil {
				cleanupErr := os.RemoveAll(p)
				if cleanupErr != nil && m.Logger != nil {
					m.Logger.Error(ctx, "workspace_prepare_cleanup_failed", "issue_id", issue.ID, "error", cleanupErr.Error())
				}
				return Info{}, e
			}
		}
		if e = os.WriteFile(prepared, []byte("ready"), 0600); e != nil {
			_ = os.RemoveAll(p)
			return Info{}, e
		}
	} else if _, e = os.Stat(prepared); e != nil {
		return Info{}, domain.Wrap(domain.ErrWorkspace, "prepared marker", fmt.Errorf("workspace is incomplete"))
	}
	return info, nil
}
func (m *Manager) BeforeRun(ctx context.Context, i Info, issue domain.Issue, h workflow.HooksConfig) error {
	return m.hook(ctx, "before_run", h.BeforeRun, h.Timeout, i, issue)
}
func (m *Manager) AfterRun(ctx context.Context, i Info, issue domain.Issue, h workflow.HooksConfig) error {
	return m.hook(ctx, "after_run", h.AfterRun, h.Timeout, i, issue)
}
func (m *Manager) hook(ctx context.Context, name, script string, timeout time.Duration, i Info, issue domain.Issue) error {
	if script == "" {
		return nil
	}
	if _, e := m.validate(i.Path, false); e != nil {
		return e
	}
	r, e := proc.Run(ctx, proc.Spec{Name: "sh", Args: []string{"-c", script}, Dir: i.Path, Env: []string{"SYMPHONY_ISSUE_ID=" + issue.ID, "SYMPHONY_ISSUE_IDENTIFIER=" + issue.Identifier, "SYMPHONY_ISSUE_TITLE=" + issue.Title}, Timeout: timeout, Grace: m.Grace}, m.OutputLimit)
	if e != nil {
		stderr := r.Stderr
		if m.Logger != nil {
			stderr = m.Logger.Redactor().String(stderr)
		}
		return domain.Wrap(domain.ErrHook, name, fmt.Errorf("%w; stderr=%s", e, stderr))
	}
	return nil
}
func (m *Manager) Remove(ctx context.Context, issue domain.Issue, h workflow.HooksConfig) error {
	p, e := m.path(issue)
	if e != nil {
		return e
	}
	if _, e = os.Lstat(p); os.IsNotExist(e) {
		return nil
	}
	owner, e := os.ReadFile(filepath.Join(p, ".symphony-owner"))
	if e != nil || string(owner) != issue.ID {
		return domain.Wrap(domain.ErrWorkspace, "ownership", fmt.Errorf("refusing removal"))
	}
	_ = m.hook(ctx, "before_remove", h.BeforeRemove, h.Timeout, Info{Path: p}, issue)
	if _, e = m.validate(p, false); e != nil {
		return e
	}
	return os.RemoveAll(p)
}
