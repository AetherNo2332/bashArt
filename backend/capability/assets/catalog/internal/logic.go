// Package internal holds the pure catalog rules: input normalisation, the
// folder ownership check and the error wrapper. No IO, no state.
package internal

import (
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/assets/api"
)

// Kinds are the asset kinds the catalog accepts.
func KindAllowed(kind string) bool {
	switch kind {
	case "image", "video", "audio", "file":
		return true
	}
	return false
}

// NormalizeCreate trims and validates one create request. An empty kind means
// "image"; anything outside the allowed set is rejected.
func NormalizeCreate(ownerUserID, name, kind string) (string, string, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	name = strings.TrimSpace(name)
	kind = strings.TrimSpace(kind)
	if ownerUserID == "" {
		return "", "", fmt.Errorf("%w: owner_user_id is required", api.ErrInvalidInput)
	}
	if name == "" {
		return "", "", fmt.Errorf("%w: name is required", api.ErrInvalidInput)
	}
	if len(name) > 255 {
		return "", "", fmt.Errorf("%w: name is longer than 255 bytes", api.ErrInvalidInput)
	}
	if kind == "" {
		kind = "image"
	}
	if !KindAllowed(kind) {
		return "", "", fmt.Errorf("%w: unknown asset kind %q", api.ErrInvalidInput, kind)
	}
	return name, kind, nil
}

// CheckFolder enforces that a folder exists and belongs to the asset owner.
func CheckFolder(folder api.AssetFolder, ownerUserID string) error {
	if folder.ID == "" {
		return fmt.Errorf("%w: folder does not exist", api.ErrNotFound)
	}
	if folder.OwnerUserID != ownerUserID {
		// A foreign folder is reported as missing: never confirm it exists.
		return fmt.Errorf("%w: folder does not belong to the owner", api.ErrNotFound)
	}
	return nil
}

// CheckPinnedVersion is the reference-side check: a consumer may only pin a
// version that actually exists.
func CheckPinnedVersion(version api.AssetVersion, assetID string, wanted int32) error {
	if version.ID == "" || version.AssetID != assetID {
		return fmt.Errorf("%w: asset %s has no version %d", api.ErrNotFound, assetID, wanted)
	}
	if version.Version != wanted {
		return fmt.Errorf("%w: asset %s returned version %d for %d", api.ErrNotFound, assetID, version.Version, wanted)
	}
	if version.ResourceID == "" {
		return fmt.Errorf("%w: version %d of asset %s has no resource", api.ErrNotFound, wanted, assetID)
	}
	return nil
}

// StoreError wraps a persistence failure in the capability sentinel.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrStoreUnavailable) || errors.Is(err, api.ErrNotFound) || errors.Is(err, api.ErrInvalidInput) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
