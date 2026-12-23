package c115

import (
	"fmt"
	"time"
)

// ErrorKind classifies 115 API failures so callers can react without parsing text.
type ErrorKind string

const (
	KindRequest   ErrorKind = "request"
	KindAuth      ErrorKind = "auth"
	KindNotFound  ErrorKind = "not_found"
	KindDuplicate ErrorKind = "duplicate"
	KindRisk      ErrorKind = "risk_control"
	KindCipher    ErrorKind = "cipher"
)

// Error is the single error type returned by this package.
type Error struct {
	Kind       ErrorKind
	Msg        string
	Errno      int
	RetryAfter time.Duration // set on KindRisk while a backoff is in effect
}

func (e *Error) Error() string {
	if e.Errno != 0 {
		return fmt.Sprintf("115 %s: %s (errno %d)", e.Kind, e.Msg, e.Errno)
	}
	return fmt.Sprintf("115 %s: %s", e.Kind, e.Msg)
}

// IsKind reports whether err is a *Error of the given kind.
func IsKind(err error, kind ErrorKind) bool {
	if err == nil {
		return false
	}
	e, ok := err.(*Error)
	return ok && e.Kind == kind
}

func newError(kind ErrorKind, msg string) *Error {
	return &Error{Kind: kind, Msg: msg}
}

func newErrno(kind ErrorKind, msg string, errno int) *Error {
	return &Error{Kind: kind, Msg: msg, Errno: errno}
}
