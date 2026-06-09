package observability

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
)

type Logger struct {
	inner    *slog.Logger
	redactor *Redactor
	fallback io.Writer
	mu       sync.Mutex
}

func New(h slog.Handler, r *Redactor) *Logger {
	if r == nil {
		r = &Redactor{}
	}
	return &Logger{inner: slog.New(h), redactor: r, fallback: os.Stderr}
}
func Default() *Logger                { return New(slog.Default().Handler(), &Redactor{}) }
func (l *Logger) Redactor() *Redactor { return l.redactor }
func (l *Logger) Log(ctx context.Context, level slog.Level, event string, attrs ...any) {
	safe := make([]any, 0, len(attrs)+2)
	safe = append(safe, "event", event)
	for _, a := range attrs {
		if s, ok := a.(string); ok {
			safe = append(safe, l.redactor.String(s))
		} else {
			safe = append(safe, a)
		}
	}
	defer func() {
		if v := recover(); v != nil {
			l.mu.Lock()
			defer l.mu.Unlock()
			fmt.Fprintf(l.fallback, "logging handler panic: %s\n", l.redactor.String(fmt.Sprint(v)))
		}
	}()
	l.inner.Log(ctx, level, event, safe...)
}
func (l *Logger) Info(ctx context.Context, e string, a ...any)  { l.Log(ctx, slog.LevelInfo, e, a...) }
func (l *Logger) Error(ctx context.Context, e string, a ...any) { l.Log(ctx, slog.LevelError, e, a...) }
