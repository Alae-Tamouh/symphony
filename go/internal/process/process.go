package process

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/openai/symphony/go/internal/domain"
	"github.com/openai/symphony/go/internal/observability"
)

type Spec struct {
	Name                        string
	Args                        []string
	Dir                         string
	Env                         []string
	Stdin                       io.Reader
	Stdout, Stderr              io.Writer
	Timeout, Grace, ReapTimeout time.Duration
}
type Result struct {
	ExitCode       int
	Stdout, Stderr string
	PID            int
}

func Command(s Spec) *exec.Cmd {
	c := exec.Command(s.Name, s.Args...)
	c.Dir = s.Dir
	c.Env = append(os.Environ(), s.Env...)
	c.Stdin = s.Stdin
	Configure(c)
	return c
}
func Run(ctx context.Context, s Spec, limit int) (Result, error) {
	if s.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.Timeout)
		defer cancel()
	}
	if s.Grace <= 0 {
		s.Grace = 2 * time.Second
	}
	if s.ReapTimeout <= 0 {
		s.ReapTimeout = 2 * time.Second
	}
	out, errout := &observability.TailBuffer{Limit: limit}, &observability.TailBuffer{Limit: limit}
	c := Command(s)
	c.Stdout = io.MultiWriter(out, writerOrDiscard(s.Stdout))
	c.Stderr = io.MultiWriter(errout, writerOrDiscard(s.Stderr))
	if e := c.Start(); e != nil {
		return Result{}, domain.Wrap(domain.ErrProcess, "start", e)
	}
	pid := c.Process.Pid
	e := WaitContext(ctx, c, s.Grace, s.ReapTimeout)
	res := Result{ExitCode: -1, Stdout: out.String(), Stderr: errout.String(), PID: pid}
	if c.ProcessState != nil {
		res.ExitCode = c.ProcessState.ExitCode()
	}
	if e != nil {
		return res, e
	}
	return res, nil
}
func writerOrDiscard(w io.Writer) io.Writer {
	if w == nil {
		return io.Discard
	}
	return w
}
func WaitContext(ctx context.Context, c *exec.Cmd, grace, reap time.Duration) error {
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case e := <-done:
		if e != nil {
			return domain.Wrap(domain.ErrProcess, "wait", e)
		}
		return nil
	case <-ctx.Done():
		_ = Terminate(c)
		t := time.NewTimer(grace)
		defer t.Stop()
		select {
		case <-done:
			return domain.Wrap(domain.ErrCancelled, "process", ctx.Err())
		case <-t.C:
			_ = Kill(c)
			rt := time.NewTimer(reap)
			defer rt.Stop()
			select {
			case <-done:
				return domain.Wrap(domain.ErrTimeout, "process termination", ctx.Err())
			case <-rt.C:
				return domain.Wrap(domain.ErrProcess, "process_unreaped", fmt.Errorf("pid %d did not reap", c.Process.Pid))
			}
		}
	}
}
