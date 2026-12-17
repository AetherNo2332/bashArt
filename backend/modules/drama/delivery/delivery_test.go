package delivery

import (
	"errors"
	"testing"

	"bashart/backend/modules/drama/api"
)

func TestZipAndCoverBounds(t *testing.T) {
	if err := ValidateZipBytes(api.MaxExportZipBytes); err != nil {
		t.Fatalf("8GiB zip must pass: %v", err)
	}
	var le *api.LimitError
	if err := ValidateZipBytes(api.MaxExportZipBytes + 1); !errors.As(err, &le) || le.Field != "zip_bytes" {
		t.Fatalf("oversize zip must carry limit, got %v", err)
	}
	if err := ValidateCoverBytes(api.MaxCoverBytes); err != nil {
		t.Fatalf("20MiB cover must pass: %v", err)
	}
	if err := ValidateCoverBytes(api.MaxCoverBytes + 1); !errors.As(err, &le) || le.Field != "cover_bytes" {
		t.Fatalf("oversize cover must carry limit, got %v", err)
	}
	if err := ValidateCoverBytes(-1); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("negative cover must be invalid, got %v", err)
	}
}

func TestImportNeverOverwritesAnotherOwner(t *testing.T) {
	if err := CheckImportOwner("u1", ""); err != nil {
		t.Fatalf("new work import passes: %v", err)
	}
	if err := CheckImportOwner("u1", "u1"); err != nil {
		t.Fatalf("same owner replacement is allowed: %v", err)
	}
	if err := CheckImportOwner("u1", "u2"); !errors.Is(err, api.ErrImportConflict) {
		t.Fatalf("foreign work must not be overwritten, got %v", err)
	}
	if err := ValidateDirection("import"); err != nil || ValidateDirection("export") != nil {
		t.Fatal("only import/export directions are valid")
	}
	if err := ValidateDirection("teleport"); !errors.Is(err, api.ErrInvalid) {
		t.Fatal("unknown direction must be invalid")
	}
	manifest := api.PackageManifest{Title: "短剧", ZipBytes: 1024, CoverBytes: 2048}
	if err := ValidateImportManifest(manifest); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
}
