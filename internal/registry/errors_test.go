package registry

import (
	"errors"
	"net/http"
	"testing"

	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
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

func TestConstructors(t *testing.T) {
	if got := Conflict("web-scraper", "1.2.0").Code; got != CodeVersionConflict {
		t.Errorf("Conflict code = %s", got)
	}
	if got := Forbidden("nope").Code; got != CodeForbidden {
		t.Errorf("Forbidden code = %s", got)
	}
	if got := Invalid("^x").Code; got != CodeInvalidConstraint {
		t.Errorf("Invalid code = %s", got)
	}
	if got := NotFoundPack("p").Code; got != CodePackNotFound {
		t.Errorf("NotFoundPack code = %s", got)
	}
	if got := NotFoundVersion("p", "1.0.0").Code; got != CodeVersionNotFound {
		t.Errorf("NotFoundVersion code = %s", got)
	}
	if got := NoMatch("p", "^9").Code; got != CodeNoMatchingVersion {
		t.Errorf("NoMatch code = %s", got)
	}
	if got := Unauthorized("x").Code; got != CodeUnauthorized {
		t.Errorf("Unauthorized code = %s", got)
	}
	v := Validation([]skillpack.FieldError{{Field: "name", Reason: "bad"}})
	if v.Code != CodeValidationFailed || len(v.Fields) != 1 {
		t.Errorf("Validation = %+v", v)
	}
	if got := Internal(errors.New("x")).Code; got != CodeInternal {
		t.Errorf("Internal code = %s", got)
	}
}
