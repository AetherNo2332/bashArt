// axis: assets.api.resource | root: Resource

package api

import (
	"time"
)

// Resource lifecycle status values recorded on resources.status (migration
// 00075). ready: committed and usable; uploading: a reservation/session still
// owns the in-flight bytes; blocked: sealed for deletion or owned by a failed
// deletion retry. An unknown fact degrades to ""; the read model must not
// fabricate a status.
const (
	ResourceStatusReady     = "ready"
	ResourceStatusUploading = "uploading"
	ResourceStatusBlocked   = "blocked"
)

// Resource is one row of the resources table.
type Resource struct {
	ID                string
	UserID            string
	Kind              string
	ObjectKey         string
	StoredBytes       int64
	IngestMode        string
	PlaybackStatus    string
	PlaybackObjectKey string
	UploadKey         string
	CreatedAt         time.Time

	// StorageLocation is "local" for a resource whose bytes live in the local
	// fallback store and "object_storage" once a successful offload switched it.
	// The storage location values are exposed as constants by the assets root
	// package (the api symbol budget is reserved for the contract types).
	StorageLocation string

	// Probe verdict persisted by the probe subpackage / the BackfillProbe sweep.
	// ProbedAt is zero while the row has not been probed yet; ProbeError records
	// the reason a probe failed so the backfill does not retry forever.
	Container      string
	VideoCodec     string
	AudioCodec     string
	Width          int
	Height         int
	DurationMillis int64
	FastStart      bool
	NeedsTranscode bool
	ProbedAt       time.Time
	ProbeError     string

	// TrashedAt is the instant the resource entered the recycle bin (soft
	// delete). Zero while the resource is active. Trashing does not reclaim
	// usage; only a hard delete does.
	TrashedAt time.Time
	// DeletionPending reports that a failed deletion outbox job still owns this
	// row: it is sealed for cleanup and cannot be restored until the retry
	// completes. DeletionError carries the last recorded failure cause.
	DeletionPending bool
	DeletionError   string

	// Fact columns added by migration 00075/00076. They record what the ingest or
	// upload path actually knew: an unknown fact stays empty/0 instead of being
	// inferred. Provider/Bucket/PublicURL are filled by the placement path
	// (storage_locations binding is wired in the B7b batch); until then they
	// degrade on read.
	MimeType     string
	SizeBytes    int64
	Provider     string
	Bucket       string
	PublicURL    string
	Status       string
	StorageLocID string
}
