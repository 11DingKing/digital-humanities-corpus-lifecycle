package apperr_test

import (
	"errors"
	"testing"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
)

func TestErrorClassificationPreservesCause(t *testing.T) {
	cause := errors.New("disk busy")
	err := apperr.Wrap(apperr.CodeUnavailable, "database is busy", cause)
	if apperr.CodeOf(err) != apperr.CodeUnavailable {
		t.Fatalf("wrong code %s", apperr.CodeOf(err))
	}
	if apperr.MessageOf(err) != "database is busy" {
		t.Fatalf("wrong message %q", apperr.MessageOf(err))
	}
	if !errors.Is(err, cause) {
		t.Fatal("wrapped cause was lost")
	}
	if err.Error() != "database is busy: disk busy" {
		t.Fatalf("unexpected error text %q", err.Error())
	}
}
func TestPlainErrorsMapToInternal(t *testing.T) {
	err := errors.New("private implementation detail")
	if apperr.CodeOf(err) != apperr.CodeInternal {
		t.Fatalf("wrong fallback code")
	}
	if apperr.MessageOf(err) != "internal server error" {
		t.Fatalf("private error leaked: %q", apperr.MessageOf(err))
	}
}
func TestNewErrorHasNoCause(t *testing.T) {
	err := apperr.New(apperr.CodeNotFound, "missing corpus")
	if !apperr.IsCode(err, apperr.CodeNotFound) {
		t.Fatal("code mismatch")
	}
	var target *apperr.Error
	if !errors.As(err, &target) {
		t.Fatal("typed error missing")
	}
	if target.Unwrap() != nil {
		t.Fatal("new error should not wrap a cause")
	}
}
func TestWrapNilReturnsNil(t *testing.T) {
	if err := apperr.Wrap(apperr.CodeInternal, "ignored", nil); err != nil {
		t.Fatalf("nil cause returned %v", err)
	}
}
