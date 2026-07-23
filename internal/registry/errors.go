package registry

import (
	"fmt"

	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
)

// Code is the stable machine code = last path segment of the problem+json "type".
type Code string

// Code constants enumerate the domain error codes (spec §1.8); each maps to a
// single HTTP status via HTTPStatus.
const (
	CodePackNotFound      Code = "pack_not_found"
	CodeVersionNotFound   Code = "version_not_found"
	CodeNoMatchingVersion Code = "no_matching_version"
	CodeVersionConflict   Code = "version_conflict"
	CodeValidationFailed  Code = "validation_failed"
	CodeInvalidConstraint Code = "invalid_constraint"
	CodePayloadTooLarge   Code = "payload_too_large"
	CodeUnauthorized      Code = "unauthorized"
	CodeForbidden         Code = "forbidden"
	CodeInternal          Code = "internal"
)

// HTTPStatus maps a Code to its HTTP status (single source of truth for the
// mapper). Numeric literals are used deliberately so the domain layer carries no
// net/http import; each value equals its named net/http constant (asserted in
// errors_test.go against http.StatusX).
func (c Code) HTTPStatus() int {
	switch c {
	case CodePackNotFound, CodeVersionNotFound, CodeNoMatchingVersion:
		return 404 // http.StatusNotFound
	case CodeVersionConflict:
		return 409 // http.StatusConflict
	case CodeValidationFailed:
		return 422 // http.StatusUnprocessableEntity
	case CodeInvalidConstraint:
		return 400 // http.StatusBadRequest
	case CodePayloadTooLarge:
		return 413 // http.StatusRequestEntityTooLarge
	case CodeUnauthorized:
		return 401 // http.StatusUnauthorized
	case CodeForbidden:
		return 403 // http.StatusForbidden
	default:
		return 500 // http.StatusInternalServerError
	}
}

// Error is the domain error carrying a Code + human detail + optional field errors.
type Error struct {
	Code   Code
	Detail string
	Fields []skillpack.FieldError // populated for validation_failed
	Err    error                  // wrapped cause
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Detail }

func (e *Error) Unwrap() error { return e.Err }

// NotFoundPack builds a pack_not_found error for the named pack.
func NotFoundPack(name string) *Error {
	return &Error{Code: CodePackNotFound, Detail: fmt.Sprintf("pack %q not found", name)}
}

// NotFoundVersion builds a version_not_found error for name@version.
func NotFoundVersion(name, version string) *Error {
	return &Error{Code: CodeVersionNotFound, Detail: fmt.Sprintf("%s@%s not found", name, version)}
}

// NoMatch builds a no_matching_version error when no version satisfies constraint.
func NoMatch(name, constraint string) *Error {
	return &Error{Code: CodeNoMatchingVersion, Detail: fmt.Sprintf("no version of %s satisfies %q", name, constraint)}
}

// Conflict builds a version_conflict error for an already-published version.
func Conflict(name, version string) *Error {
	return &Error{Code: CodeVersionConflict, Detail: fmt.Sprintf("%s@%s is already published and versions are immutable", name, version)}
}

// Invalid builds an invalid_constraint error for an unparseable version/constraint.
func Invalid(constraint string) *Error {
	return &Error{Code: CodeInvalidConstraint, Detail: fmt.Sprintf("%q is not a valid version or constraint", constraint)}
}

// Unauthorized builds an unauthorized error with the given detail.
func Unauthorized(detail string) *Error {
	return &Error{Code: CodeUnauthorized, Detail: detail}
}

// Forbidden builds a forbidden error with the given detail.
func Forbidden(detail string) *Error {
	return &Error{Code: CodeForbidden, Detail: detail}
}

// Validation builds a validation_failed error carrying the per-field failures.
func Validation(fields []skillpack.FieldError) *Error {
	return &Error{Code: CodeValidationFailed, Detail: "the uploaded skill pack failed validation", Fields: fields}
}

// Internal wraps an unexpected cause as an internal error.
func Internal(err error) *Error {
	return &Error{Code: CodeInternal, Detail: "internal error", Err: err}
}
