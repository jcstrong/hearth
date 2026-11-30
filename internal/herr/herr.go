// Package herr defines the error type shared by every Hearth entry point.
// Each error has a stable machine-readable code and a hint an agent can act on.
package herr

import (
	"errors"
	"fmt"
)

// Error is returned by the service layer and rendered by CLI, REST and MCP.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	FixHint string `json:"fix_hint,omitempty"`
	Err     error  `json:"-"`
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Err)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error { return e.Err }

// New creates an error without an underlying cause.
func New(code, message, fixHint string) *Error {
	return &Error{Code: code, Message: message, FixHint: fixHint}
}

// Wrap creates an error that keeps err as its cause.
func Wrap(err error, code, message, fixHint string) *Error {
	return &Error{Code: code, Message: message, FixHint: fixHint, Err: err}
}

// From returns err as *Error. Unknown errors are wrapped with code "internal".
func From(err error) *Error {
	var he *Error
	if errors.As(err, &he) {
		return he
	}
	return Wrap(err, "internal", "unexpected error", "re-run with --log-level debug and report the issue")
}
