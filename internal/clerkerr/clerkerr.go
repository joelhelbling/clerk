// Package clerkerr defines clerk's typed error surface and exit-code taxonomy.
package clerkerr

import (
	"errors"
	"fmt"
)

// Code is a stable machine-readable error code.
type Code string

const (
	// CodeOK is not an error; listed for completeness of the taxonomy.
	CodeOK Code = "ok"
	// CodeAPIError: provider (Gmail/IMAP) call failed. Retryable.
	CodeAPIError Code = "api_error"
	// CodePermissionDenied: agent profile refuses the operation.
	// Do not retry — report to user.
	CodePermissionDenied Code = "permission_denied"
	// CodeAuthError: missing/expired credentials.
	CodeAuthError Code = "auth_error"
	// CodeConfigError: unreadable or invalid profile/config.
	CodeConfigError Code = "config_error"
	// CodeInvalidInput: caller passed something invalid; a corrected
	// example is included in Allowed when the valid set is enumerable.
	CodeInvalidInput Code = "invalid_input"
)

// Error is clerk's structured error, rendered as JSON on the error path.
type Error struct {
	Code    Code     `json:"code"`
	Message string   `json:"message"`
	Allowed []string `json:"allowed,omitempty"`
	// PermissionDenied is true for CodePermissionDenied errors.
	PermissionDenied bool `json:"permission_denied,omitempty"`
}

func (e *Error) Error() string {
	return e.Message
}

// New wraps arbitrary errors into a clerk error of the given code.
func New(code Code, format string, args ...any) *Error {
	e := &Error{Code: code, Message: fmt.Sprintf(format, args...)}
	if code == CodePermissionDenied {
		e.PermissionDenied = true
	}
	return e
}

// PermissionDenied builds a denial that enumerates the valid set so an
// agent can self-correct in one retry.
func PermissionDenied(message string, allowed []string) *Error {
	return &Error{
		Code:             CodePermissionDenied,
		Message:          message,
		Allowed:          allowed,
		PermissionDenied: true,
	}
}

// InvalidInput builds an input error, optionally enumerating valid values.
func InvalidInput(message string, allowed []string) *Error {
	return &Error{Code: CodeInvalidInput, Message: message, Allowed: allowed}
}

// ExitCode maps an error to the process exit code.
// 0 success, 1 api/config/input error, 2 permission denied, 3 auth error.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var ce *Error
	if errors.As(err, &ce) {
		switch ce.Code {
		case CodePermissionDenied:
			return 2
		case CodeAuthError:
			return 3
		default:
			return 1
		}
	}
	return 1
}
