// Package delivery owns the D09 import/export bounds: an export archive is at
// most 8GB, a cover at most 20MB, and an import never overwrites a work owned
// by somebody else. The real archive executor arrives through the Packager
// port; this package holds only the pure rules.
package delivery

import (
	"fmt"
	"strings"

	"bashart/backend/modules/drama/api"
)

// ValidateDirection accepts only import/export.
func ValidateDirection(direction string) error {
	switch strings.TrimSpace(direction) {
	case api.PackageImport, api.PackageExport:
		return nil
	}
	return fmt.Errorf("%w: unknown package direction %q", api.ErrInvalid, direction)
}

// ValidateZipBytes enforces the 8GB archive bound.
func ValidateZipBytes(n int64) error {
	if n < 0 {
		return fmt.Errorf("%w: negative zip size", api.ErrInvalid)
	}
	if n > api.MaxExportZipBytes {
		return &api.LimitError{Field: "zip_bytes", Limit: int(api.MaxExportZipBytes), Actual: int(n)}
	}
	return nil
}

// ValidateCoverBytes enforces the 20MB cover bound.
func ValidateCoverBytes(n int64) error {
	if n < 0 {
		return fmt.Errorf("%w: negative cover size", api.ErrInvalid)
	}
	if n > api.MaxCoverBytes {
		return &api.LimitError{Field: "cover_bytes", Limit: int(api.MaxCoverBytes), Actual: int(n)}
	}
	return nil
}

// ValidateManifest validates the sizes recorded in a manifest. A zero size
// means "not recorded yet"; only positive values are checked.
func ValidateManifest(m api.PackageManifest) error {
	if m.ZipBytes > 0 {
		if err := ValidateZipBytes(m.ZipBytes); err != nil {
			return err
		}
	}
	if m.CoverBytes > 0 {
		if err := ValidateCoverBytes(m.CoverBytes); err != nil {
			return err
		}
	}
	return nil
}

// CheckImportOwner refuses an import that would overwrite an existing work of
// another owner. An empty existingOwner means the target ID is new.
func CheckImportOwner(callerUserID, existingOwnerUserID string) error {
	if existingOwnerUserID != "" && existingOwnerUserID != callerUserID {
		return fmt.Errorf("%w: target work belongs to another user", api.ErrImportConflict)
	}
	return nil
}

// ValidateImportManifest checks that an import manifest carries a work title
// that satisfies the same 80-character bound as a created work.
func ValidateImportManifest(m api.PackageManifest) error {
	if m.Title != "" {
		if n := len([]rune(m.Title)); n > api.MaxNameChars {
			return &api.LimitError{Field: "name", Limit: api.MaxNameChars, Actual: n}
		}
	}
	return ValidateManifest(m)
}
