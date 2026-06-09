package integration

import (
	"context"
	"github.com/openai/symphony/go/internal/app"
	"os"
	"testing"
	"time"
)

func TestRealSmoke(t *testing.T) {
	if os.Getenv("SYMPHONY_REAL_SMOKE") != "1" {
		t.Skip("set SYMPHONY_REAL_SMOKE=1 and SYMPHONY_REAL_WORKFLOW to run against disposable Linear/Codex resources")
	}
	p := os.Getenv("SYMPHONY_REAL_WORKFLOW")
	if p == "" {
		t.Fatal("SYMPHONY_REAL_WORKFLOW is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if e := app.Run(ctx, []string{p}); e != nil {
		t.Fatal(e)
	}
}
