// Package apperr defines the user-facing error type shared by all server
// layers and maps lower-level errors onto HTTP status codes.
package apperr

import (
	"errors"
	"fmt"
	"net/http"

	"dev-assistant/internal/mindmap"
	"dev-assistant/internal/store"
)

// Error carries an HTTP status and a message that is safe to show to the user.
type Error struct {
	Status int
	Msg    string
	Err    error
}

func (e *Error) Error() string { return e.Msg }

// Unwrap exposes the wrapped cause.
func (e *Error) Unwrap() error { return e.Err }

// New builds an error with an explicit status.
func New(status int, format string, args ...any) *Error {
	return &Error{Status: status, Msg: fmt.Sprintf(format, args...)}
}

// BadRequest reports invalid input.
func BadRequest(format string, args ...any) *Error {
	return New(http.StatusBadRequest, format, args...)
}

// Unauthorized reports a missing or wrong credential.
func Unauthorized(format string, args ...any) *Error {
	return New(http.StatusUnauthorized, format, args...)
}

// Forbidden reports a refused operation.
func Forbidden(format string, args ...any) *Error { return New(http.StatusForbidden, format, args...) }

// NotFound reports a missing resource.
func NotFound(format string, args ...any) *Error { return New(http.StatusNotFound, format, args...) }

// Conflict reports a concurrent modification.
func Conflict(format string, args ...any) *Error { return New(http.StatusConflict, format, args...) }

// Internal wraps an unexpected failure without leaking its details.
func Internal(err error) *Error {
	return &Error{Status: http.StatusInternalServerError, Msg: "服务器内部错误", Err: err}
}

// Status returns the HTTP status that matches err.
func Status(err error) int {
	var ae *Error
	switch {
	case err == nil:
		return http.StatusOK
	case errors.As(err, &ae):
		return ae.Status
	case errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, store.ErrConflict):
		return http.StatusConflict
	}
	var me *mindmap.Error
	if errors.As(err, &me) {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

// Message returns the text to show for err.
func Message(err error) string {
	var ae *Error
	if errors.As(err, &ae) {
		return ae.Msg
	}
	if Status(err) == http.StatusInternalServerError {
		return "服务器内部错误"
	}
	return err.Error()
}
