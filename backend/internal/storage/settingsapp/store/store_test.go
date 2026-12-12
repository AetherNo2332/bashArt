package store

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/storage/settingsapp"
)

func TestMapSettingsErrorPreservesNotFoundIdentity(t *testing.T) {
	cause := fmt.Errorf("load platform setting: %w", gorm.ErrRecordNotFound)
	err := mapSettingsError(cause)
	if err.Error() != cause.Error() {
		t.Fatalf("error text = %q, want %q", err.Error(), cause.Error())
	}
	if !errors.Is(err, settingsapp.ErrNotFound) {
		t.Fatal("missing row is not settingsapp.ErrNotFound")
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("unwrap chain lost gorm.ErrRecordNotFound")
	}
	var typed settingsError
	if !errors.As(err, &typed) {
		t.Fatal("mapped error is not settingsError")
	}
	if errors.Is(err, errors.New("unrelated")) {
		t.Fatal("mapped error matched an unrelated target")
	}
}

func TestMapSettingsErrorPassesOtherErrorsThrough(t *testing.T) {
	plain := errors.New("database unavailable")
	if got := mapSettingsError(plain); got != plain {
		t.Fatalf("passthrough = %v, want original", got)
	}
	if got := mapSettingsError(nil); got != nil {
		t.Fatalf("nil mapped to %v", got)
	}
	if errors.Is(mapSettingsError(plain), settingsapp.ErrNotFound) {
		t.Fatal("passthrough error matched ErrNotFound")
	}
}
