package registry

import (
	"net/http"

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

// HTTPStatus maps a Code to its HTTP status (single source of truth for the mapper).
func (c Code) HTTPStatus() int {
	switch c {
	case CodePackNotFound, CodeVersionNotFound, CodeNoMatchingVersion:
		return http.StatusNotFound
	case CodeVersionConflict:
		return http.StatusConflict
	case CodeValidationFailed:
		return http.StatusUnprocessableEntity
	case CodeInvalidConstraint:
		return http.StatusBadRequest
	case CodePayloadTooLarge:
		return http.StatusRequestEntityTooLarge
	case CodeUnauthorized:
		return http.StatusUnauthorized
	case CodeForbidden:
		return http.StatusForbidden
	default:
		return http.StatusInternalServerError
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
