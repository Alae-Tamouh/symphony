package domain

import "fmt"

type Category string

const (
	ErrWorkflow  Category = "workflow"
	ErrTracker   Category = "tracker"
	ErrWorkspace Category = "workspace"
	ErrHook      Category = "hook"
	ErrAgent     Category = "agent"
	ErrProtocol  Category = "protocol"
	ErrProcess   Category = "process"
	ErrTimeout   Category = "timeout"
	ErrCancelled Category = "cancelled"
	ErrHost      Category = "host"
)

type Error struct {
	Category Category
	Op       string
	Err      error
}

func (e *Error) Error() string {
	if e.Err == nil {
		return string(e.Category) + ": " + e.Op
	}
	return fmt.Sprintf("%s: %s: %v", e.Category, e.Op, e.Err)
}
func (e *Error) Unwrap() error                    { return e.Err }
func Wrap(c Category, op string, err error) error { return &Error{Category: c, Op: op, Err: err} }
