// axis: assets.api.catalog | root: AssetCatalog

package api

import (
	"context"
	"time"
)

// AssetCatalog owns the catalog: assets, folders, versions and representations.
// Pin is the read-side check a consumer runs before it commits a reference, so a
// reference can never point at a version that does not exist. Every read and
// write is owner scoped: a foreign asset, folder or version is reported as
// ErrNotFound and never confirmed to exist. AddVersion assigns the next version
// number of the asset (1, 2, ...) and AddRepresentation attaches a derivative
// resource to an existing version of an asset the caller owns.
type AssetCatalog interface {
	Create(ctx context.Context, ownerUserID, folderID, name, kind string) (Asset, error)
	CreateFolder(ctx context.Context, ownerUserID, parentID, name string) (AssetFolder, error)
	Get(ctx context.Context, ownerUserID, assetID string) (Asset, error)
	// AddVersion appends the next version of an asset the caller owns, binding it
	// to one resource of the same owner. The assigned Version is the current
	// maximum + 1.
	AddVersion(ctx context.Context, ownerUserID, assetID, resourceID string) (AssetVersion, error)
	// AddRepresentation appends one derivative (thumbnail, playback, preview)
	// resource to a version whose asset belongs to the caller.
	AddRepresentation(ctx context.Context, ownerUserID, versionID, kind, resourceID string) (AssetRepresentation, error)
	Pin(ctx context.Context, ownerUserID, assetID string, version int32) (AssetVersion, error)
	// ListFolders returns one ordered page of the owner's catalog folders. The
	// listing is always owner scoped: a foreign folder is never returned, and an
	// empty owner or unknown sort is ErrInvalidInput.
	ListFolders(ctx context.Context, ownerUserID string, filter AssetFolderFilter) (AssetFolderPage, error)
}

// AssetFolderFilter narrows the owner-scoped catalog folder listing.
// OwnerUserID is required and always supplied by the capability (the HTTP
// surface passes the resolved caller). ParentID restricts to the direct
// children of one folder when non-empty; RootOnly restricts to top-level
// folders (ParentID must be empty). Keyword matches Name as a substring. Sort
// is one of SortCreatedAtDesc (default), SortCreatedAtAsc, SortNameAsc or
// SortNameDesc. Page defaults to 1 and PageSize to 20, clamped to 1..100.
type AssetFolderFilter struct {
	OwnerUserID string
	ParentID    string
	RootOnly    bool
	Keyword     string
	Sort        string
	Page        int
	PageSize    int
}

// AssetFolderPage is one page of the owner's catalog folders plus its total.
type AssetFolderPage struct {
	Items    []AssetFolder
	Total    int64
	Page     int
	PageSize int
}

// Asset is one catalog entry.
type Asset struct {
	ID          string
	OwnerUserID string
	FolderID    string
	Name        string
	Kind        string
	Status      string
	CreatedAt   time.Time
}

// AssetVersion binds one asset version to the resource that stores its bytes.
type AssetVersion struct {
	ID              string
	AssetID         string
	Version         int32
	ResourceID      string
	CreatedAt       time.Time
	Representations []AssetRepresentation
}

// AssetRepresentation is one derivative (thumbnail, playback, preview) of a
// version, each pointing at its own resource.
type AssetRepresentation struct {
	ID             string
	AssetVersionID string
	Kind           string
	ResourceID     string
	CreatedAt      time.Time
}

// AssetFolder is one node of the catalog tree.
type AssetFolder struct {
	ID          string
	OwnerUserID string
	ParentID    string
	Name        string
	CreatedAt   time.Time
}
