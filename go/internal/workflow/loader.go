package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/observability"
)

type Revision struct {
	Path, ID, Prompt string
	Config           Config
}
type Loader struct {
	Env      func(string) string
	Redactor *observability.Redactor
}

func ResolvePath(arg string) (string, error) {
	if arg == "" {
		arg = "WORKFLOW.md"
	}
	p, e := filepath.Abs(arg)
	if e != nil {
		return "", e
	}
	return p, nil
}
func (l Loader) Load(path string) (Revision, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return Revision{}, domain.Wrap(domain.ErrWorkflow, "read", e)
	}
	front, body, e := split(string(b))
	if e != nil {
		return Revision{}, e
	}
	cfg := Defaults()
	if e = parse(front, &cfg); e != nil {
		return Revision{}, e
	}
	if l.Env == nil {
		l.Env = os.Getenv
	}
	if e = l.resolve(path, &cfg); e != nil {
		return Revision{}, e
	}
	if e = Validate(cfg); e != nil {
		return Revision{}, e
	}
	h := sha256.Sum256(b)
	return Revision{path, hex.EncodeToString(h[:]), strings.TrimSpace(body), cfg}, nil
}
func split(s string) (string, string, error) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if !strings.HasPrefix(s, "---\n") {
		return "", s, nil
	}
	rest := s[4:]
	i := strings.Index(rest, "\n---")
	if i < 0 {
		return "", "", domain.Wrap(domain.ErrWorkflow, "front matter", fmt.Errorf("unterminated"))
	}
	end := i + 4
	if len(rest) > end && rest[end] == '\n' {
		end++
	}
	return rest[:i], rest[end:], nil
}

// parse implements the small YAML subset used by Symphony: nested maps, scalars, block strings and inline/list items.
func parse(s string, c *Config) error {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	section := ""
	subsection := ""
	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		if strings.TrimSpace(raw) == "" || strings.HasPrefix(strings.TrimSpace(raw), "#") {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		t := strings.TrimSpace(raw)
		if indent == 0 {
			if !strings.HasSuffix(t, ":") {
				return domain.Wrap(domain.ErrWorkflow, "yaml", fmt.Errorf("line %d", i+1))
			}
			section = strings.TrimSuffix(t, ":")
			subsection = ""
			continue
		}
		parts := strings.SplitN(t, ":", 2)
		if len(parts) != 2 {
			return domain.Wrap(domain.ErrWorkflow, "yaml", fmt.Errorf("line %d", i+1))
		}
		key, val := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if section == "codex" && indent == 2 && key == "turn_sandbox_policy" && val == "" {
			subsection = key
			continue
		}
		if section == "codex" && indent > 2 && subsection == "turn_sandbox_policy" {
			if c.Codex.TurnSandboxPolicy == nil {
				c.Codex.TurnSandboxPolicy = map[string]any{}
			}
			if val == "true" || val == "false" {
				c.Codex.TurnSandboxPolicy[key] = val == "true"
			} else {
				c.Codex.TurnSandboxPolicy[key] = scalar(val)
			}
			continue
		}
		if indent == 2 {
			subsection = ""
		}
		if val == "|" {
			var block []string
			for i+1 < len(lines) {
				n := lines[i+1]
				ni := len(n) - len(strings.TrimLeft(n, " "))
				if strings.TrimSpace(n) != "" && ni <= indent {
					break
				}
				i++
				if len(n) >= indent+2 {
					n = n[indent+2:]
				}
				block = append(block, n)
			}
			val = strings.Join(block, "\n")
		} else if val == "" {
			var items []string
			for i+1 < len(lines) {
				n := lines[i+1]
				nt := strings.TrimSpace(n)
				ni := len(n) - len(strings.TrimLeft(n, " "))
				if nt == "" {
					i++
					continue
				}
				if ni <= indent {
					break
				}
				if strings.HasPrefix(nt, "- ") {
					items = append(items, scalar(strings.TrimPrefix(nt, "- ")))
					i++
					continue
				}
				if section == "agent" && key == "max_concurrent_agents_by_state" {
					kv := strings.SplitN(nt, ":", 2)
					if len(kv) != 2 {
						return domain.Wrap(domain.ErrWorkflow, "agent.max_concurrent_agents_by_state", fmt.Errorf("line %d", i+2))
					}
					num, e := integer(kv[1])
					if e != nil || num <= 0 {
						return domain.Wrap(domain.ErrWorkflow, "agent.max_concurrent_agents_by_state", fmt.Errorf("invalid limit"))
					}
					c.Agent.MaxByState[strings.ToLower(strings.TrimSpace(kv[0]))] = num
					i++
					continue
				}
				break
			}
			if len(items) > 0 {
				val = "[" + strings.Join(items, ",") + "]"
			}
		}
		if e := set(c, section, key, val); e != nil {
			return domain.Wrap(domain.ErrWorkflow, section+"."+key, e)
		}
	}
	return nil
}
func scalar(v string) string { v = strings.TrimSpace(v); return strings.Trim(v, "\"'") }
func list(v string) []string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
		v = v[1 : len(v)-1]
	}
	out := []string{}
	for _, x := range strings.Split(v, ",") {
		x = scalar(x)
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}
func dur(v string) (time.Duration, error) {
	n, e := strconv.Atoi(scalar(v))
	return time.Duration(n) * time.Millisecond, e
}
func integer(v string) (int, error) { return strconv.Atoi(scalar(v)) }
func set(c *Config, s, k, v string) error {
	var e error
	switch s + "." + k {
	case "tracker.kind":
		c.Tracker.Kind = scalar(v)
	case "tracker.endpoint":
		c.Tracker.Endpoint = scalar(v)
	case "tracker.api_key":
		c.Tracker.APIKey = scalar(v)
	case "tracker.project_slug":
		c.Tracker.ProjectSlug = scalar(v)
	case "tracker.required_labels":
		c.Tracker.RequiredLabels = list(v)
	case "tracker.active_states":
		c.Tracker.ActiveStates = list(v)
	case "tracker.terminal_states":
		c.Tracker.TerminalStates = list(v)
	case "polling.interval_ms":
		c.Polling.Interval, e = dur(v)
	case "workspace.root":
		c.Workspace.Root = scalar(v)
	case "hooks.after_create":
		c.Hooks.AfterCreate = v
	case "hooks.before_run":
		c.Hooks.BeforeRun = v
	case "hooks.after_run":
		c.Hooks.AfterRun = v
	case "hooks.before_remove":
		c.Hooks.BeforeRemove = v
	case "hooks.timeout_ms":
		c.Hooks.Timeout, e = dur(v)
	case "agent.max_concurrent_agents":
		c.Agent.MaxConcurrent, e = integer(v)
	case "agent.max_turns":
		c.Agent.MaxTurns, e = integer(v)
	case "agent.max_retry_backoff_ms":
		c.Agent.MaxRetryBackoff, e = dur(v)
	case "codex.command":
		c.Codex.Command = scalar(v)
	case "codex.approval_policy":
		c.Codex.ApprovalPolicy = scalar(v)
	case "codex.thread_sandbox":
		c.Codex.ThreadSandbox = scalar(v)
	case "codex.read_timeout_ms":
		c.Codex.ReadTimeout, e = dur(v)
	case "codex.turn_timeout_ms":
		c.Codex.TurnTimeout, e = dur(v)
	case "codex.stall_timeout_ms":
		c.Codex.StallTimeout, e = dur(v)
	}
	return e
}
func (l Loader) resolve(path string, c *Config) error {
	resolve := func(v string, secret bool) (string, error) {
		if strings.HasPrefix(v, "$") {
			v = l.Env(strings.TrimPrefix(v, "$"))
			if v == "" {
				return "", fmt.Errorf("environment variable is empty")
			}
			if secret && l.Redactor != nil {
				l.Redactor.Register(v)
			}
		}
		return v, nil
	}
	var e error
	if c.Tracker.APIKey == "" && c.Tracker.Kind == "linear" {
		c.Tracker.APIKey = l.Env("LINEAR_API_KEY")
	}
	c.Tracker.APIKey, e = resolve(c.Tracker.APIKey, true)
	if c.Tracker.APIKey != "" && l.Redactor != nil {
		l.Redactor.Register(c.Tracker.APIKey)
	}
	if e != nil && c.Tracker.Kind == "linear" {
		return domain.Wrap(domain.ErrWorkflow, "tracker.api_key", e)
	}
	root := c.Workspace.Root
	if root == "" {
		root = filepath.Join(os.TempDir(), "symphony_workspaces")
	}
	root, e = resolve(root, false)
	if e != nil {
		return e
	}
	if strings.HasPrefix(root, "~/") {
		home, _ := os.UserHomeDir()
		root = filepath.Join(home, root[2:])
	}
	if !filepath.IsAbs(root) {
		root = filepath.Join(filepath.Dir(path), root)
	}
	c.Workspace.Root, e = filepath.Abs(root)
	return e
}
func Validate(c Config) error {
	if c.Tracker.Kind != "linear" && c.Tracker.Kind != "fake" {
		return domain.Wrap(domain.ErrWorkflow, "tracker.kind", fmt.Errorf("unsupported %q", c.Tracker.Kind))
	}
	if c.Tracker.Kind == "linear" && (c.Tracker.ProjectSlug == "" || c.Tracker.APIKey == "") {
		return domain.Wrap(domain.ErrWorkflow, "tracker", fmt.Errorf("project_slug and api_key are required"))
	}
	if c.Polling.Interval <= 0 || c.Hooks.Timeout <= 0 || c.Agent.MaxConcurrent <= 0 || c.Agent.MaxTurns <= 0 || c.Agent.MaxRetryBackoff <= 0 {
		return domain.Wrap(domain.ErrWorkflow, "validation", fmt.Errorf("durations and limits must be positive"))
	}
	if c.Codex.Command == "" {
		return domain.Wrap(domain.ErrWorkflow, "codex.command", fmt.Errorf("required"))
	}
	return nil
}

type Reloader struct {
	Loader  Loader
	Path    string
	current *Revision
}

func (r *Reloader) Reload() (Revision, bool, error) {
	rev, e := r.Loader.Load(r.Path)
	if e != nil {
		if r.current != nil {
			return *r.current, false, e
		}
		return Revision{}, false, e
	}
	changed := r.current == nil || r.current.ID != rev.ID
	r.current = &rev
	return rev, changed, nil
}
