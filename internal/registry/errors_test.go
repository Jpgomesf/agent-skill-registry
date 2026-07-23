package registry

import (
	"errors"
	"net/http"
	"testing"
)

func TestCodeHTTPStatus(t *testing.T) {
	tests := []struct {
		code Code
		want int
	}{
		{CodePackNotFound, http.StatusNotFound},
		{CodeVersionNotFound, http.StatusNotFound},
		{CodeNoMatchingVersion, http.StatusNotFound},
		{CodeVersionConflict, http.StatusConflict},
		{CodeValidationFailed, http.StatusUnprocessableEntity},
		{CodeInvalidConstraint, http.StatusBadRequest},
		{CodePayloadTooLarge, http.StatusRequestEntityTooLarge},
		{CodeUnauthorized, http.StatusUnauthorized},
		{CodeForbidden, http.StatusForbidden},
		{CodeInternal, http.StatusInternalServerError},
	}
	for _, tt := range tests {
		if got := tt.code.HTTPStatus(); got != tt.want {
			t.Errorf("%s: got %d want %d", tt.code, got, tt.want)
		}
	}
}

func TestErrorUnwrap(t *testing.T) {
	cause := errors.New("boom")
	e := &Error{Code: CodeInternal, Detail: "x", Err: cause}
	if !errors.Is(e, cause) {
		t.Fatal("expected errors.Is to find wrapped cause")
	}
	if e.Error() == "" {
		t.Fatal("Error() must be non-empty")
	}
}
