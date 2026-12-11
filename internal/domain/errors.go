package domain

import "fmt"

type ErrorCode string

const (
	ErrorNotFound    ErrorCode = "NOT_FOUND"
	ErrorUnsupported ErrorCode = "UNSUPPORTED"
	ErrorUnavailable ErrorCode = "UNAVAILABLE"
	ErrorPermission  ErrorCode = "PERMISSION_DENIED"
	ErrorInvalid     ErrorCode = "INVALID"
	ErrorConflict    ErrorCode = "CONFLICT"
	ErrorAmbiguous   ErrorCode = "AMBIGUOUS"
	ErrorStale       ErrorCode = "STALE"
	ErrorPartial     ErrorCode = "PARTIAL"
	ErrorUnknown     ErrorCode = "UNKNOWN"
)

type DomainError struct {
	Code   ErrorCode
	Op     string
	Entity string
	Err    error
}

func (e *DomainError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Op, e.Err)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Op)
}

func (e *DomainError) Unwrap() error { return e.Err }

func NewError(code ErrorCode, op, entity string, err error) *DomainError {
	return &DomainError{Code: code, Op: op, Entity: entity, Err: err}
}
