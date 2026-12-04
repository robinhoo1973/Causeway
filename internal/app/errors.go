package app

import "errors"

// Error codes shared by the helper protocol, the Web API and the CLI.
const (
	CodeInvalid      = "invalid"      // the request or a field is invalid
	CodeConflict     = "conflict"     // the section changed since it was read
	CodeBusy         = "busy"         // another operation holds the lock
	CodeNotFound     = "not_found"    // the named object does not exist
	CodeUnavailable  = "unavailable"  // the privileged backend is not reachable
	CodePrecondition = "precondition" // config unreadable or another prerequisite unmet
	CodeInternal     = "internal"     // anything else
)

// Error is an error with a machine-readable code and an optional field name
// that survives the helper protocol, so clients can react without parsing
// Chinese messages.
type Error struct {
	Code    string `json:"code"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
	cause   error
}

func (e *Error) Error() string { return e.Message }

// Unwrap keeps errors.Is working for a wrapped cause within one process.
func (e *Error) Unwrap() error { return e.cause }

// ErrorCode returns the code of err, CodeInternal when it has none.
func ErrorCode(err error) string {
	var typed *Error
	if errors.As(err, &typed) && typed.Code != "" {
		return typed.Code
	}
	return CodeInternal
}

// asError converts any error into *Error, keeping the code of a typed one.
func asError(err error) *Error {
	var typed *Error
	if errors.As(err, &typed) {
		if typed.Code == "" {
			return &Error{Code: CodeInternal, Field: typed.Field, Message: typed.Message}
		}
		return typed
	}
	return &Error{Code: CodeInternal, Message: err.Error()}
}

// invalid marks a validation failure as CodeInvalid without changing its text.
func invalid(err error) error {
	if err == nil {
		return nil
	}
	var typed *Error
	if errors.As(err, &typed) {
		return err
	}
	return &Error{Code: CodeInvalid, Message: err.Error(), cause: err}
}
