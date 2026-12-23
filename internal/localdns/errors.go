package localdns

import (
	"errors"
	"fmt"
)

// Sentinel kinds, so callers (the HTTP API) can map errors to status codes.
var (
	ErrInvalid  = errors.New("invalid")
	ErrConflict = errors.New("conflict")
	ErrNotFound = errors.New("not found")
)

// Error carries a message that is safe to show to an admin and a kind to branch on.
type Error struct {
	Kind error
	Msg  string
}

func (e *Error) Error() string        { return e.Msg }
func (e *Error) Is(target error) bool { return target == e.Kind }

func invalidf(format string, a ...any) error  { return &Error{ErrInvalid, fmt.Sprintf(format, a...)} }
func conflictf(format string, a ...any) error { return &Error{ErrConflict, fmt.Sprintf(format, a...)} }
