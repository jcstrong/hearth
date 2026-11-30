package herr

import (
	"errors"
	"fmt"
	"testing"
)

func TestFromKeepsWrappedHearthError(t *testing.T) {
	he := New("not_found", "missing", "create it first")
	got := From(fmt.Errorf("outer: %w", he))
	if got != he {
		t.Fatalf("From should return the wrapped *Error, got %#v", got)
	}
}

func TestFromWrapsUnknownError(t *testing.T) {
	cause := errors.New("boom")
	got := From(cause)
	if got.Code != "internal" || !errors.Is(got, cause) {
		t.Fatalf("got %#v", got)
	}
}
