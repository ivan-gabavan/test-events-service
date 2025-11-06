package httpapi

type ErrorCode string

const (
	codeInvalidJSON            ErrorCode = "INVALID_JSON"
	codeRequestBodyEmpty       ErrorCode = "REQUEST_BODY_EMPTY"
	codeUnexpectedTrailingData ErrorCode = "UNEXPECTED_TRAILING_DATA"
	codeInvalidRequest         ErrorCode = "INVALID_REQUEST"
	codeInvalidQuery           ErrorCode = "INVALID_QUERY"
	codeValidationFailed       ErrorCode = "VALIDATION_FAILED"
	codeActiveEventNotFound    ErrorCode = "ACTIVE_EVENT_NOT_FOUND"
	codeInternalError          ErrorCode = "INTERNAL_ERROR"
)
