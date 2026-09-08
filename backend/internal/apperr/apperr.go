package apperr

import (
	"errors"
	"fmt"
	"maps"

	"github.com/go-playground/validator/v10"
)

type Code string

func (c Code) String() string {
	return string(c)
}

const (
	CodeValidation   Code = "VALIDATION"
	CodeBadRequest   Code = "BAD_REQUEST"
	CodeUnauthorized Code = "UNAUTHORIZED"
	CodeForbidden    Code = "FORBIDDEN"
	CodeNotFound     Code = "NOT_FOUND"
	CodeConflict     Code = "CONFLICT"
	CodeUnavailable  Code = "UNAVAILABLE"
	CodeInternal     Code = "INTERNAL"
)

func IsClientFault(err error) bool {
	var appErr *Error
	if !errors.As(err, &appErr) {
		return false
	}

	switch appErr.code {
	case CodeValidation, CodeBadRequest, CodeUnauthorized, CodeForbidden,
		CodeNotFound, CodeConflict:
		return true
	default:
		return false
	}
}

type Error struct {
	code   Code
	msg    string
	fields map[string]string
	cause  error
}

func (e *Error) Error() string {
	if e.cause == nil {
		return fmt.Sprintf("%s: %s", e.code, e.msg)
	}
	return fmt.Sprintf("%s: %s: %v", e.code, e.msg, e.cause)
}

func (e *Error) Unwrap() error { return e.cause }

func (e *Error) Code() Code { return e.code }

func (e *Error) Msg() string { return e.msg }

func (e *Error) Fields() map[string]string {
	if e.fields == nil {
		return nil
	}
	out := make(map[string]string, len(e.fields))
	maps.Copy(out, e.fields)
	return out
}

func As(err error) (*Error, bool) {
	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr, true
	}
	return nil, false
}

func newErr(code Code, msg string, cause error) *Error {
	return &Error{code: code, msg: msg, cause: cause}
}

func BadRequest(msg string) *Error { return newErr(CodeBadRequest, msg, nil) }

func NotFound(msg string) *Error { return newErr(CodeNotFound, msg, nil) }

func Unauthorized(msg string) *Error { return newErr(CodeUnauthorized, msg, nil) }

func Forbidden(msg string) *Error { return newErr(CodeForbidden, msg, nil) }

func Conflict(msg string) *Error { return newErr(CodeConflict, msg, nil) }

func Unavailable(msg string, cause error) *Error { return newErr(CodeUnavailable, msg, cause) }

func Internal(msg string, cause error) *Error { return newErr(CodeInternal, msg, cause) }

func Validation(msg string, fields map[string]string) *Error {
	return &Error{code: CodeValidation, msg: msg, fields: fields}
}

func FromValidator(err error) *Error {
	var invalid *validator.InvalidValidationError
	if errors.As(err, &invalid) {
		return Internal("invalid validation target", err)
	}

	var verrs validator.ValidationErrors
	if !errors.As(err, &verrs) {
		return Internal("validation failed", err)
	}

	fields := make(map[string]string, len(verrs))
	for _, fe := range verrs {
		fields[fe.Field()] = describeTag(fe)
	}
	return Validation("request validation failed", fields)
}

func describeTag(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "field is required"
	case "min":
		return fmt.Sprintf("must be at least %s", fe.Param())
	case "max":
		return fmt.Sprintf("must be at most %s", fe.Param())
	case "oneof":
		return fmt.Sprintf("must be one of: %s", fe.Param())
	default:
		return fmt.Sprintf("failed on %s", fe.Tag())
	}
}
