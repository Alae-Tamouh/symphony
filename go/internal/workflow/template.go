package workflow

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/openai/symphony/go/internal/domain"
)

type PromptData struct {
	Issue   domain.Issue
	Attempt *int
}

var liquidTag = regexp.MustCompile(`(?s)({{.*?}}|{%.*?%})`)

// Render implements the strict Liquid subset required by the shared workflow contract:
// variable interpolation and nested if/else/endif blocks. Unknown variables and tags fail.
func Render(src string, d PromptData) (string, error) {
	ctx := map[string]any{"issue": issueMap(d.Issue), "attempt": d.Attempt}
	out, pos, stop, err := renderBlock(src, 0, ctx, nil)
	if err != nil {
		return "", domain.Wrap(domain.ErrWorkflow, "template render", err)
	}
	if stop != "" || pos != len(src) {
		return "", domain.Wrap(domain.ErrWorkflow, "template render", fmt.Errorf("unexpected %s", stop))
	}
	out = strings.TrimSpace(out)
	if out == "" {
		return "You are working on an issue from Linear.", nil
	}
	return out, nil
}
func renderBlock(src string, start int, ctx map[string]any, stops map[string]bool) (string, int, string, error) {
	var b strings.Builder
	pos := start
	for pos < len(src) {
		loc := liquidTag.FindStringIndex(src[pos:])
		if loc == nil {
			b.WriteString(src[pos:])
			return b.String(), len(src), "", nil
		}
		lo, hi := pos+loc[0], pos+loc[1]
		b.WriteString(src[pos:lo])
		token := src[lo:hi]
		pos = hi
		if strings.HasPrefix(token, "{{") {
			expr := strings.TrimSpace(token[2 : len(token)-2])
			v, ok := lookup(ctx, expr)
			if !ok {
				return "", pos, "", fmt.Errorf("unknown variable %q", expr)
			}
			b.WriteString(formatLiquid(v))
			continue
		}
		tag := strings.TrimSpace(token[2 : len(token)-2])
		name := strings.Fields(tag)
		if len(name) == 0 {
			return "", pos, "", fmt.Errorf("empty tag")
		}
		if stops != nil && stops[name[0]] {
			return b.String(), pos, name[0], nil
		}
		switch name[0] {
		case "if":
			if len(name) != 2 {
				return "", pos, "", fmt.Errorf("invalid if")
			}
			v, ok := lookup(ctx, name[1])
			if !ok {
				return "", pos, "", fmt.Errorf("unknown variable %q", name[1])
			}
			truth := truthy(v)
			yes, p, stop, e := renderBlock(src, pos, ctx, map[string]bool{"else": true, "endif": true})
			if e != nil {
				return "", p, "", e
			}
			pos = p
			no := ""
			if stop == "else" {
				no, p, stop, e = renderBlock(src, pos, ctx, map[string]bool{"endif": true})
				if e != nil {
					return "", p, "", e
				}
				pos = p
			}
			if stop != "endif" {
				return "", pos, "", fmt.Errorf("unterminated if")
			}
			if truth {
				b.WriteString(yes)
			} else {
				b.WriteString(no)
			}
		default:
			return "", pos, "", fmt.Errorf("unknown tag %q", name[0])
		}
	}
	return b.String(), pos, "", nil
}
func lookup(ctx map[string]any, path string) (any, bool) {
	parts := strings.Split(path, ".")
	var v any = ctx
	for _, p := range parts {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		v, ok = m[p]
		if !ok {
			return nil, false
		}
	}
	return v, true
}
func truthy(v any) bool {
	if v == nil {
		return false
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Ptr {
		return !rv.IsNil()
	}
	switch x := v.(type) {
	case string:
		return x != ""
	case bool:
		return x
	case []string:
		return len(x) > 0
	}
	return true
}
func formatLiquid(v any) string {
	if v == nil {
		return ""
	}
	if p, ok := v.(*int); ok {
		if p == nil {
			return ""
		}
		return fmt.Sprint(*p)
	}
	if t, ok := v.(time.Time); ok {
		return t.Format(time.RFC3339)
	}
	if labels, ok := v.([]string); ok {
		return strings.Join(labels, ", ")
	}
	return fmt.Sprint(v)
}
func issueMap(i domain.Issue) map[string]any {
	labels := make([]string, len(i.Labels))
	for n, l := range i.Labels {
		labels[n] = l.Name
	}
	return map[string]any{"id": i.ID, "identifier": i.Identifier, "title": i.Title, "description": i.Description, "state": i.State, "state_type": i.StateType, "url": i.URL, "priority": i.Priority, "labels": labels, "blocked": i.Blocked, "created_at": i.CreatedAt, "updated_at": i.UpdatedAt}
}
func Continuation(attempt int) string {
	return fmt.Sprintf("Continue working on the issue. This is continuation attempt %d; inspect the existing workspace and complete the remaining work.", attempt)
}
