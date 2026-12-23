// axis: assets.catalog | root: T

// Package catalog enforces one invariant: a reference may only be committed against
// an asset version that exists. Pin validates the version (and loads its
// representations) before a consumer stores the reference.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/catalog/internal"
)

// assets is the narrow asset row port.
type assets interface {
	InsertAsset(ctx context.Context, a api.Asset) error
	Asset(ctx context.Context, assetID string) (api.Asset, error)
}

// versions is the narrow version + representation row port.
type versions interface {
	AssetVersion(ctx context.Context, assetID string, version int32) (api.AssetVersion, error)
	Representations(ctx context.Context, versionID string) ([]api.AssetRepresentation, error)
}

// folders is the narrow folder row port.
type folders interface {
	AssetFolder(ctx context.Context, folderID string) (api.AssetFolder, error)
	ListAssetFolders(ctx context.Context, filter api.AssetFolderFilter) (api.AssetFolderPage, error)
}

// Deps is the subpackage's complete dependency statement.
type Deps struct {
	Assets   assets
	Versions versions
	Folders  folders
	Now      func() time.Time
	NewID    func() (string, error)
}

// T is the catalog facade. Its fields are frozen at construction.
type T struct {
	assets   assets
	versions versions
	folders  folders
	now      func() time.Time
	newID    func() (string, error)
}

// New validates the ports.
func New(deps Deps) (*T, error) {
	if deps.Assets == nil || deps.Versions == nil || deps.Folders == nil {
		return nil, fmt.Errorf("%w: catalog needs Assets, Versions and Folders", api.ErrInvalidInput)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: catalog needs Now and NewID", api.ErrInvalidInput)
	}
	return &T{
		assets:   deps.Assets,
		versions: deps.Versions,
		folders:  deps.Folders,
		now:      deps.Now,
		newID:    deps.NewID,
	}, nil
}

// Create registers one asset, validating its folder when one is named.
func (t *T) Create(ctx context.Context, ownerUserID, folderID, name, kind string) (api.Asset, error) {
	name, kind, err := internal.NormalizeCreate(ownerUserID, name, kind)
	if err != nil {
		return api.Asset{}, err
	}
	if folderID != "" {
		folder, err := t.folders.AssetFolder(ctx, folderID)
		if errors.Is(err, api.ErrNotFound) {
			return api.Asset{}, fmt.Errorf("%w: folder %s does not exist", api.ErrNotFound, folderID)
		}
		if err != nil {
			return api.Asset{}, internal.StoreError(err)
		}
		if err := internal.CheckFolder(folder, ownerUserID); err != nil {
			return api.Asset{}, err
		}
	}
	id, err := t.newID()
	if err != nil {
		return api.Asset{}, err
	}
	asset := api.Asset{
		ID:          id,
		OwnerUserID: ownerUserID,
		FolderID:    folderID,
		Name:        name,
		Kind:        kind,
		Status:      "active",
		CreatedAt:   t.now(),
	}
	if err := t.assets.InsertAsset(ctx, asset); err != nil {
		return api.Asset{}, internal.StoreError(err)
	}
	return asset, nil
}

// Get returns one asset by identity, scoped to its owner: an asset of another
// user is reported as ErrNotFound so its existence is never confirmed.
func (t *T) Get(ctx context.Context, ownerUserID, assetID string) (api.Asset, error) {
	if ownerUserID == "" || assetID == "" {
		return api.Asset{}, fmt.Errorf("%w: owner_user_id and asset_id are required", api.ErrInvalidInput)
	}
	asset, err := t.assets.Asset(ctx, assetID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.Asset{}, fmt.Errorf("%w: asset %s", api.ErrNotFound, assetID)
		}
		return api.Asset{}, internal.StoreError(err)
	}
	if asset.OwnerUserID != ownerUserID {
		return api.Asset{}, fmt.Errorf("%w: asset %s", api.ErrNotFound, assetID)
	}
	return asset, nil
}

// Pin is the reference-side check: the version must exist and carry a resource.
// It returns the version with its representations so the consumer can store the
// exact binding it verified. The asset must belong to ownerUserID: pinning a
// foreign asset is ErrNotFound, exactly like a missing one.
func (t *T) Pin(ctx context.Context, ownerUserID, assetID string, version int32) (api.AssetVersion, error) {
	if ownerUserID == "" || assetID == "" {
		return api.AssetVersion{}, fmt.Errorf("%w: owner_user_id and asset_id are required", api.ErrInvalidInput)
	}
	if version <= 0 {
		return api.AssetVersion{}, fmt.Errorf("%w: version must be positive", api.ErrInvalidInput)
	}
	asset, err := t.assets.Asset(ctx, assetID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.AssetVersion{}, fmt.Errorf("%w: asset %s", api.ErrNotFound, assetID)
		}
		return api.AssetVersion{}, internal.StoreError(err)
	}
	if asset.OwnerUserID != ownerUserID {
		return api.AssetVersion{}, fmt.Errorf("%w: asset %s", api.ErrNotFound, assetID)
	}
	pinned, err := t.versions.AssetVersion(ctx, assetID, version)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.AssetVersion{}, fmt.Errorf("%w: asset %s has no version %d", api.ErrNotFound, assetID, version)
		}
		return api.AssetVersion{}, internal.StoreError(err)
	}
	if err := internal.CheckPinnedVersion(pinned, assetID, version); err != nil {
		return api.AssetVersion{}, err
	}
	representations, err := t.versions.Representations(ctx, pinned.ID)
	if err != nil {
		return api.AssetVersion{}, internal.StoreError(err)
	}
	pinned.Representations = representations
	return pinned, nil
}

// ListFolders returns one owner-scoped page of catalog folders. The owner is
// always bound by the capability (never taken from the page/filter payload);
// the filter's sort, parent and root constraints stay in the store query.
func (t *T) ListFolders(ctx context.Context, ownerUserID string, filter api.AssetFolderFilter) (api.AssetFolderPage, error) {
	owner := strings.TrimSpace(ownerUserID)
	if owner == "" {
		return api.AssetFolderPage{}, fmt.Errorf("%w: owner_user_id is required", api.ErrInvalidInput)
	}
	filter.OwnerUserID = owner
	if strings.TrimSpace(filter.ParentID) != "" && filter.RootOnly {
		return api.AssetFolderPage{}, fmt.Errorf("%w: parent_id and root=true cannot be combined", api.ErrInvalidInput)
	}
	page, err := t.folders.ListAssetFolders(ctx, filter)
	if err != nil {
		return api.AssetFolderPage{}, internal.StoreError(err)
	}
	return page, nil
}
