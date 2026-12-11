package adapters

import "fmt"

type ErrorCategory string

const (
	ErrorConfiguration     ErrorCategory = "CONFIGURATION_ERROR"
	ErrorAuthentication    ErrorCategory = "AUTHENTICATION_ERROR"
	ErrorAuthorization     ErrorCategory = "AUTHORIZATION_ERROR"
	ErrorConnection        ErrorCategory = "CONNECTION_ERROR"
	ErrorTimeout           ErrorCategory = "TIMEOUT"
	ErrorRateLimited       ErrorCategory = "RATE_LIMITED"
	ErrorSourceUnavailable ErrorCategory = "SOURCE_UNAVAILABLE"
	ErrorNotFound          ErrorCategory = "NOT_FOUND"
	ErrorUnsupported       ErrorCategory = "UNSUPPORTED"
	ErrorInvalidResponse   ErrorCategory = "INVALID_RESPONSE"
	ErrorNormalization     ErrorCategory = "NORMALIZATION_ERROR"
	ErrorPartialResult     ErrorCategory = "PARTIAL_RESULT"
	ErrorConflict          ErrorCategory = "CONFLICT"
	ErrorInternal          ErrorCategory = "INTERNAL_ADAPTER_ERROR"
)

type AdapterError struct {
	Category  ErrorCategory
	Operation string
	Cause     error
}

func (e *AdapterError) Error() string {
	if e.Cause == nil {
		return fmt.Sprintf("%s: %s", e.Category, e.Operation)
	}
	return fmt.Sprintf("%s: %s: %v", e.Category, e.Operation, e.Cause)
}

func (e *AdapterError) Unwrap() error { return e.Cause }

func NewError(category ErrorCategory, operation string, cause error) *AdapterError {
	return &AdapterError{Category: category, Operation: operation, Cause: cause}
}
