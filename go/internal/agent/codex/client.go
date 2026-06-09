package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"github.com/openai/symphony/go/internal/agent"
	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/observability"
	proc "github.com/openai/symphony/go/internal/process"
	"github.com/openai/symphony/go/internal/workflow"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const maxFrame = 10 << 20

type Client struct {
	Grace, ReapTimeout time.Duration
	DiagnosticLimit    int
}
type message struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *rpcError       `json:"error,omitempty"`
}
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}
type response struct {
	msg message
	err error
}
type transport struct {
	enc           *json.Encoder
	writeMu       sync.Mutex
	mu            sync.Mutex
	pending       map[int64]chan response
	notifications chan message
	requests      chan message
	done          chan struct{}
	closeOnce     sync.Once
	closeErr      error
	next          atomic.Int64
}

func newTransport(w io.Writer, r io.Reader) *transport {
	t := &transport{enc: json.NewEncoder(w), pending: map[int64]chan response{}, notifications: make(chan message, 128), requests: make(chan message, 32), done: make(chan struct{})}
	go t.read(r)
	return t
}
func (t *transport) read(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxFrame)
	for sc.Scan() {
		var m message
		if e := json.Unmarshal(sc.Bytes(), &m); e != nil {
			t.close(e)
			return
		}
		if len(m.ID) > 0 && m.Method == "" {
			var id int64
			if e := json.Unmarshal(m.ID, &id); e != nil {
				t.close(e)
				return
			}
			t.mu.Lock()
			ch := t.pending[id]
			delete(t.pending, id)
			t.mu.Unlock()
			if ch != nil {
				ch <- response{msg: m}
			}
			continue
		}
		if len(m.ID) > 0 && m.Method != "" {
			select {
			case t.requests <- m:
			case <-t.done:
				return
			}
			continue
		}
		select {
		case t.notifications <- m:
		case <-t.done:
			return
		}
	}
	if e := sc.Err(); e != nil {
		t.close(e)
	} else {
		t.close(io.EOF)
	}
}
func (t *transport) close(e error) {
	t.closeOnce.Do(func() {
		t.closeErr = e
		close(t.done)
		t.mu.Lock()
		defer t.mu.Unlock()
		for id, ch := range t.pending {
			ch <- response{err: e}
			delete(t.pending, id)
		}
	})
}
func (t *transport) write(v any) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	return t.enc.Encode(v)
}
func (t *transport) notify(m string, p any) error {
	return t.write(map[string]any{"method": m, "params": p})
}
func (t *transport) call(ctx context.Context, timeout time.Duration, m string, p any) (json.RawMessage, error) {
	id := t.next.Add(1)
	ch := make(chan response, 1)
	t.mu.Lock()
	t.pending[id] = ch
	t.mu.Unlock()
	if e := t.write(map[string]any{"id": id, "method": m, "params": p}); e != nil {
		return nil, e
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		t.remove(id)
		return nil, ctx.Err()
	case <-timer.C:
		t.remove(id)
		return nil, domain.Wrap(domain.ErrTimeout, m, fmt.Errorf("response timeout"))
	case r := <-ch:
		if r.err != nil {
			return nil, r.err
		}
		if r.msg.Error != nil {
			return nil, domain.Wrap(domain.ErrProtocol, m, fmt.Errorf("rpc %d: %s", r.msg.Error.Code, r.msg.Error.Message))
		}
		return r.msg.Result, nil
	}
}
func (t *transport) remove(id int64) { t.mu.Lock(); delete(t.pending, id); t.mu.Unlock() }
func (t *transport) respondUnsupported(m message) error {
	var id any
	if e := json.Unmarshal(m.ID, &id); e != nil {
		return e
	}
	return t.write(map[string]any{"id": id, "error": map[string]any{"code": -32601, "message": "unsupported by non-interactive Symphony client"}})
}
func (c *Client) Run(ctx context.Context, r agent.Request, sink chan<- agent.Event) (agent.Result, error) {
	if r.Workspace == "" {
		return agent.Result{}, domain.Wrap(domain.ErrAgent, "cwd", fmt.Errorf("required"))
	}
	cmd := proc.Command(proc.Spec{Name: "sh", Args: []string{"-c", r.Config.Command}, Dir: r.Workspace})
	stdin, e := cmd.StdinPipe()
	if e != nil {
		return agent.Result{}, e
	}
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		return agent.Result{}, e
	}
	stderr, e := cmd.StderrPipe()
	if e != nil {
		return agent.Result{}, e
	}
	if e = cmd.Start(); e != nil {
		return agent.Result{}, domain.Wrap(domain.ErrAgent, "start", e)
	}
	diag := &observability.TailBuffer{Limit: c.DiagnosticLimit}
	if diag.Limit == 0 {
		diag.Limit = 64 << 10
	}
	go io.Copy(diag, stderr)
	t := newTransport(stdin, stdout)
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	defer func() {
		_ = proc.Terminate(cmd)
		select {
		case <-wait:
		case <-time.After(durationOr(c.Grace, 2*time.Second)):
			_ = proc.Kill(cmd)
			select {
			case <-wait:
			case <-time.After(durationOr(c.ReapTimeout, 2*time.Second)):
			}
		}
	}()
	read := durationOr(r.Config.ReadTimeout, 5*time.Second)
	if _, e = t.call(ctx, read, "initialize", map[string]any{"clientInfo": map[string]any{"name": "symphony_go", "title": "Symphony Go", "version": "0.1.0"}}); e != nil {
		return agent.Result{}, e
	}
	if e = t.notify("initialized", map[string]any{}); e != nil {
		return agent.Result{}, e
	}
	threadID := r.ThreadID
	if threadID == "" {
		raw, e := t.call(ctx, read, "thread/start", map[string]any{"cwd": r.Workspace, "sandbox": r.Config.ThreadSandbox})
		if e != nil {
			return agent.Result{}, e
		}
		var tr struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
		}
		if e = json.Unmarshal(raw, &tr); e != nil || tr.Thread.ID == "" {
			return agent.Result{}, domain.Wrap(domain.ErrProtocol, "thread response", e)
		}
		threadID = tr.Thread.ID
	} else {
		if _, e = t.call(ctx, read, "thread/resume", map[string]any{"threadId": threadID}); e != nil {
			return agent.Result{}, e
		}
	}
	max := r.MaxTurns
	if max <= 0 {
		max = 1
	}
	res := agent.Result{ThreadID: threadID}
	for turnNo := 1; turnNo <= max; turnNo++ {
		prompt := r.Prompt
		if turnNo > 1 {
			prompt = fmt.Sprintf("Continue working on the issue. This is continuation turn %d; inspect the existing workspace and complete remaining work.", turnNo)
		}
		params := map[string]any{"threadId": threadID, "cwd": r.Workspace, "approvalPolicy": r.Config.ApprovalPolicy, "sandboxPolicy": r.Config.TurnSandboxPolicy, "input": []map[string]any{{"type": "text", "text": prompt}}}
		raw, e := t.call(ctx, read, "turn/start", params)
		if e != nil {
			return res, e
		}
		var trn struct {
			Turn struct {
				ID string `json:"id"`
			} `json:"turn"`
		}
		if e = json.Unmarshal(raw, &trn); e != nil || trn.Turn.ID == "" {
			return res, domain.Wrap(domain.ErrProtocol, "turn response", e)
		}
		res.TurnID = trn.Turn.ID
		res.SessionID = threadID + "-" + res.TurnID
		res.Turns = turnNo
		emit(ctx, sink, agent.Event{Kind: "session_started", ThreadID: threadID, TurnID: res.TurnID, SessionID: res.SessionID})
		if e = c.waitTurn(ctx, t, r.Config, res, sink); e != nil {
			return res, e
		}
	}
	res.Outcome = agent.OutcomeTurnLimit
	return res, nil
}
func (c *Client) waitTurn(ctx context.Context, t *transport, cfg workflow.CodexConfig, res agent.Result, sink chan<- agent.Event) error {
	turnTimer := time.NewTimer(durationOr(cfg.TurnTimeout, time.Hour))
	defer turnTimer.Stop()
	var stall *time.Timer
	var stallC <-chan time.Time
	if cfg.StallTimeout > 0 {
		stall = time.NewTimer(cfg.StallTimeout)
		stallC = stall.C
		defer stall.Stop()
	}
	reset := func() {
		if stall != nil {
			if !stall.Stop() {
				select {
				case <-stall.C:
				default:
				}
			}
			stall.Reset(cfg.StallTimeout)
		}
	}
	for {
		select {
		case <-ctx.Done():
			_ = t.notify("turn/interrupt", map[string]any{"threadId": res.ThreadID, "turnId": res.TurnID})
			return domain.Wrap(domain.ErrCancelled, "turn", ctx.Err())
		case <-turnTimer.C:
			return domain.Wrap(domain.ErrTimeout, "turn", fmt.Errorf("deadline exceeded"))
		case <-stallC:
			_ = t.notify("turn/interrupt", map[string]any{"threadId": res.ThreadID, "turnId": res.TurnID})
			return domain.Wrap(domain.ErrTimeout, "stall", fmt.Errorf("no protocol activity"))
		case <-t.done:
			return domain.Wrap(domain.ErrProtocol, "read", t.closeErr)
		case req := <-t.requests:
			reset()
			lower := strings.ToLower(req.Method)
			_ = t.respondUnsupported(req)
			if strings.Contains(lower, "approval") {
				return domain.Wrap(domain.ErrAgent, "approval denied", fmt.Errorf("%s", req.Method))
			}
			if strings.Contains(lower, "requestuserinput") {
				return domain.Wrap(domain.ErrAgent, "input required", fmt.Errorf("%s", req.Method))
			}
			if strings.Contains(lower, "tool") {
				emit(ctx, sink, agent.Event{Kind: "unsupported_tool", SessionID: res.SessionID, Message: req.Method})
			}
		case m := <-t.notifications:
			reset()
			kind := m.Method
			if kind == "turn/completed" {
				var completed struct {
					Turn struct {
						Status string `json:"status"`
						Error  *struct {
							Message string `json:"message"`
						} `json:"error"`
					} `json:"turn"`
				}
				_ = json.Unmarshal(m.Params, &completed)
				switch completed.Turn.Status {
				case "failed":
					msg := "turn failed"
					if completed.Turn.Error != nil {
						msg = completed.Turn.Error.Message
					}
					return domain.Wrap(domain.ErrAgent, "turn failed", fmt.Errorf("%s", msg))
				case "interrupted":
					return domain.Wrap(domain.ErrCancelled, "turn", fmt.Errorf("interrupted"))
				}
				emit(ctx, sink, agent.Event{Kind: "completed", SessionID: res.SessionID})
				return nil
			}
			emit(ctx, sink, agent.Event{Kind: kind, SessionID: res.SessionID, Message: string(m.Params)})
		}
	}
}
func durationOr(v, d time.Duration) time.Duration {
	if v <= 0 {
		return d
	}
	return v
}
func emit(ctx context.Context, s chan<- agent.Event, e agent.Event) {
	if s == nil {
		return
	}
	select {
	case s <- e:
	case <-ctx.Done():
	}
}
