// axis: assets.api.resource-reader | root: ResourceReader

package api

import (
	"context"
)

// ResourceReader returns the stored bytes of one owner-scoped resource no
// matter where the storage layer keeps them. The resource row's
// StorageLocation is authoritative: "local" (or the empty zero value) reads
// through the local port and "object_storage" reads through the object-storage
// port. A missing or foreign resource is ErrNotFound. An unknown storage
// location or a failed backing read is ErrStoreUnavailable: the reader never
// falls back to another location or to another owner's bytes.
type ResourceReader interface {
	ReadResource(ctx context.Context, userID, resourceID string) ([]byte, error)
}
