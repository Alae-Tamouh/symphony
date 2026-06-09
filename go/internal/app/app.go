package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/openai/symphony/go/internal/agent/codex"
	"github.com/openai/symphony/go/internal/observability"
	"github.com/openai/symphony/go/internal/orchestrator"
	"github.com/openai/symphony/go/internal/runner"
	"github.com/openai/symphony/go/internal/tracker"
	trackerfake "github.com/openai/symphony/go/internal/tracker/fake"
	"github.com/openai/symphony/go/internal/tracker/linear"
	"github.com/openai/symphony/go/internal/workflow"
	"github.com/openai/symphony/go/internal/workspace"
)

func Run(ctx context.Context, args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("usage: symphony [path-to-WORKFLOW.md]")
	}
	arg := ""
	if len(args) == 1 {
		arg = args[0]
	}
	path, e := workflow.ResolvePath(arg)
	if e != nil {
		return e
	}
	redactor := &observability.Redactor{}
	log := observability.New(slog.NewJSONHandler(os.Stderr, nil), redactor)
	reload := &workflow.Reloader{Loader: workflow.Loader{Redactor: redactor}, Path: path}
	rev, _, e := reload.Reload()
	if e != nil {
		return e
	}
	ws, e := workspace.New(rev.Config.Workspace.Root, log)
	if e != nil {
		return e
	}
	var tr tracker.Tracker
	switch rev.Config.Tracker.Kind {
	case "linear":
		tr = linear.New(rev.Config.Tracker.Endpoint, rev.Config.Tracker.APIKey)
	case "fake":
		tr = &trackerfake.Tracker{}
	default:
		return fmt.Errorf("unsupported tracker %q", rev.Config.Tracker.Kind)
	}
	ar := &runner.Runner{Workspace: ws, Agent: &codex.Client{}}
	o := &orchestrator.Orchestrator{Tracker: tr, Runner: ar, Workspace: ws, Reload: reload, Logger: log}
	log.Info(ctx, "service_started", "workflow", path)
	e = o.Run(ctx)
	log.Info(context.Background(), "service_stopped")
	return e
}
