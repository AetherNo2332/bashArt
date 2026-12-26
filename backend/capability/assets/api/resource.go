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
	ID                string    `json:"id"`
	UserID            string    `json:"user_id"`
	Kind              string    `json:"kind"`
	ObjectKey         string    `json:"object_key"`
	StoredBytes       int64     `json:"stored_bytes"`
	IngestMode        string    `json:"ingest_mode"`
	PlaybackStatus    string    `json:"playback_status"`
	PlaybackObjectKey string    `json:"playback_object_key"`
	UploadKey         string    `json:"upload_key"`
	CreatedAt         time.Time `json:"created_at"`

	// StorageLocation is "local" for a resource whose bytes live in the local
	// fallback store and "object_storage" once a successful offload switched it.
	// The storage location values are exposed as constants by the assets root
	// package (the api symbol budget is reserved for the contract types).
	StorageLocation string `json:"storage_location"`

	// Probe verdict persisted by the probe subpackage / the BackfillProbe sweep.
	// ProbedAt is zero while the row has not been probed yet; ProbeError records
	// the reason a probe failed so the backfill does not retry forever.
	Container      string    `json:"container"`
	VideoCodec     string    `json:"video_codec"`
	AudioCodec     string    `json:"audio_codec"`
	Width          int       `json:"width"`
	Height         int       `json:"height"`
	DurationMillis int64     `json:"duration_millis"`
	FastStart      bool      `json:"fast_start"`
	NeedsTranscode bool      `json:"needs_transcode"`
	ProbedAt       time.Time `json:"probed_at"`
	ProbeError     string    `json:"probe_error"`

	// TrashedAt is the instant the resource entered the recycle bin (soft
	// delete). Zero while the resource is active. Trashing does not reclaim
	// usage; only a hard delete does.
	TrashedAt time.Time `json:"trashed_at"`
	// DeletionPending reports that a failed deletion outbox job still owns this
	// row: it is sealed for cleanup and cannot be restored until the retry
	// completes. DeletionError carries the last recorded failure cause.
	DeletionPending bool   `json:"deletion_pending"`
	DeletionError   string `json:"deletion_error"`

	// Fact columns added by migration 00075/00076. They record what the ingest or
	// upload path actually knew: an unknown fact stays empty/0 instead of being
	// inferred. Provider/Bucket/PublicURL are filled by the placement path
	// (storage_locations binding is wired in the B7b batch); until then they
	// degrade on read.
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
	Provider     string `json:"provider"`
	Bucket       string `json:"bucket"`
	PublicURL    string `json:"public_url"`
	Status       string `json:"status"`
	StorageLocID string `json:"storage_loc_id"`
}
