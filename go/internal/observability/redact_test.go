package observability

import (
	"context"
	"log/slog"
	"strings"
	"testing"
)

func TestRedactionAndTail(t *testing.T) {
	r := &Redactor{}
	r.Register("secret")
	if strings.Contains(r.String("xsecret"), "secret") {
		t.Fatal()
	}
	b := TailBuffer{Limit: 3}
	b.Write([]byte("abcdef"))
	if !strings.Contains(b.String(), "def") {
		t.Fatal()
	}
}

type panicHandler struct{}

func (panicHandler) Enabled(context.Context, slog.Level) bool  { return true }
func (panicHandler) Handle(context.Context, slog.Record) error { panic("handler secret") }
func (panicHandler) WithAttrs([]slog.Attr) slog.Handler        { return panicHandler{} }
func (panicHandler) WithGroup(string) slog.Handler             { return panicHandler{} }
func TestHandlerPanicIsContained(t *testing.T) {
	r := &Redactor{}
	r.Register("secret")
	l := New(panicHandler{}, r)
	l.Log(context.Background(), slog.LevelInfo, "event", "value", "secret")
}
