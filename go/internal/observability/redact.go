package observability

import (
	"strings"
	"sync"
)

type Redactor struct {
	mu      sync.RWMutex
	secrets []string
}

func (r *Redactor) Register(v string) {
	if v == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.secrets {
		if s == v {
			return
		}
	}
	r.secrets = append(r.secrets, v)
}
func (r *Redactor) String(v string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := v
	for _, s := range r.secrets {
		out = strings.ReplaceAll(out, s, "[REDACTED]")
	}
	return out
}

type TailBuffer struct {
	Limit     int
	data      []byte
	truncated bool
}

func (b *TailBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if b.Limit <= 0 {
		return n, nil
	}
	if len(p) >= b.Limit {
		b.data = append(b.data[:0], p[len(p)-b.Limit:]...)
		b.truncated = true
		return n, nil
	}
	if len(b.data)+len(p) > b.Limit {
		drop := len(b.data) + len(p) - b.Limit
		b.data = append(b.data[drop:], p...)
		b.truncated = true
	} else {
		b.data = append(b.data, p...)
	}
	return n, nil
}
func (b *TailBuffer) String() string {
	if b.truncated {
		return "[truncated]\n" + string(b.data)
	}
	return string(b.data)
}
