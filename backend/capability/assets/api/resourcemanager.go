// axis: assets.api.resource-manager | root: ResourceManager

package api

import (
	"context"
	"time"

	storagequotaapi "bashart/backend/capability/storagequota/api"
)

// ResourceManager owns the lifecycle of stored objects: reserve, ingest, delete
// and resolve. Every method is idempotent on (user_id, upload_key) so a retried
// request never creates a second resource or a second session.
type ResourceManager interface {
	// ReserveUpload records the upload admission reservation through the injected
	// storagequota port. It is idempotent on (user_id, upload_key): a live
	// reservation of the same size is returned unchanged, a live reservation of
	// another size is ErrInvalidInput, and an expired one is released and
	// replaced. An upload that already materialised a resource is never reserved
	// again: the zero Reservation (empty ID and Size, UserID/UploadKey set) is
	// returned with nil error.
	ReserveUpload(ctx context.Context, req UploadRequest) (Reservation, error)
	// ReleaseUpload releases the reservation of an upload that will not be
	// completed (cancel, failure, expiry sweep), restoring its share of the
	// daily budget. Releasing an absent reservation is a no-op.
	ReleaseUpload(ctx context.Context, userID, uploadKey string) error
	// UploadChunk stores one chunk of a chunked upload, opening the session on
	// first use and reusing the existing one for the same (user_id, upload_key).
	UploadChunk(ctx context.Context, req ChunkRequest) (ChunkState, error)
	// CompleteChunk joins the stored chunks, registers the resource and closes
	// the session.
	CompleteChunk(ctx context.Context, req UploadRequest) (Resource, error)
	// RegisterDirect records a resource that the client uploaded straight to
	// object storage.
	RegisterDirect(ctx context.Context, req UploadRequest) (Resource, error)
	// RegisterStore records a resource the server fetched and stored itself.
	RegisterStore(ctx context.Context, req UploadRequest) (Resource, error)
	// Resource reads one resource owned by userID. A foreign resource and a
	// missing one are both ErrNotFound: the capability never confirms that
	// another user's resource exists. The row is written only after its bytes
	// were committed, so a returned row is ready; the caller compares Kind.
	Resource(ctx context.Context, userID, resourceID string) (Resource, error)
	// PutBytes stores server-supplied bytes and registers their resource (task
	// result persistence, media recovery). It is the server-side bytes entry:
	// nothing is written until admission passes, then the object is stored and
	// the resource row, used bytes and reservation consumption commit together.
	// It is idempotent on (user_id, upload_key): an existing resource is
	// returned without rewriting the object or charging again. UserID,
	// UploadKey and data must be non-empty; TotalSize is 0 (inferred from data)
	// or exactly len(data); Kind defaults to "file".
	PutBytes(ctx context.Context, req UploadRequest, data []byte) (Resource, error)
	// DeleteResources arbitrates cross-domain references and deletes physical
	// objects before the database rows.
	DeleteResources(ctx context.Context, userID string, resourceIDs []string) (DeleteResult, error)
	// ResolveURL signs one stable read URL for a resource and mode.
	ResolveURL(ctx context.Context, userID, resourceID, mode string) (ResolvedURL, error)
	// ListResources applies the resource filter and returns one ordered page.
	// The caller-facing HTTP surface always binds UserID to the resolved caller
	// (foreign scope is refused); the admin surface may leave it empty to span
	// owners. State selects active, trashed or all rows; every Scopes entry must
	// match one opaque ownership binding of the resource.
	ListResources(ctx context.Context, filter AdminResourceFilter) (AdminResourcePage, error)
	// TrashResources moves owned, unreferenced resources into the recycle bin
	// (soft delete). The row and its bytes stay, quota usage stays charged and
	// the resource is sealed so no new reference can be acquired. A referenced
	// resource is reported in TrashResult.Referenced and left untouched. Only a
	// real hard delete reclaims usage and the stored bytes.
	TrashResources(ctx context.Context, userID string, resourceIDs []string) (TrashResult, error)
	// RestoreResources clears the trash seal of owned resources. A resource
	// whose hard delete failed is still owned by the deletion outbox and is
	// reported Failed with reason deletion_pending instead of being restored.
	RestoreResources(ctx context.Context, userID string, resourceIDs []string) (RestoreResult, error)
	// BindResourceScope records one opaque ownership scope (for example the
	// "project" or "canvas" key chosen by the calling domain) on an owned,
	// active resource. It is idempotent. A scope binding is an ownership index,
	// not a content reference: it never blocks trash/purge and is removed with
	// the resource row when the resource is actually deleted. It is stored in
	// the capability's durable reference ledger under the reserved "scope:"
	// kind/ref_id namespace, which consumer ref ids must not reuse.
	BindResourceScope(ctx context.Context, userID, resourceID string, scope ResourceScope) error
	// UnbindResourceScope removes one ownership scope binding of an owned
	// resource. A missing binding is a no-op; a foreign resource is ErrNotFound.
	UnbindResourceScope(ctx context.Context, userID, resourceID string, scope ResourceScope) error
}

// UploadRequest is the identity of one upload. Mode selects direct, store or
// chunk ingest; the same UploadKey always maps to one resource.
// seam: assets/resource-manager / 上传准入端口入参（handler 由本地 wire 构造），不出 wire
type UploadRequest struct {
	UserID    string
	UploadKey string
	TotalSize int64
	Mode      string
	ObjectKey string
	Kind      string
	MimeType  string
}

// ChunkRequest carries one chunk. Data is nil on the completing call.
// seam: assets/resource-manager / 分块端口入参（Data []byte），不出 wire
type ChunkRequest struct {
	UserID    string
	UploadKey string
	Index     int32
	TotalSize int64
	Data      []byte
}

// ChunkState is the durable session row plus the parts received so far.
// PartSizes is the byte length of each received part (keyed by index), so a
// re-upload of one index replaces its previous length: ReceivedBytes always
// equals the sum of the lengths currently stored.
// ChunkState keeps the session part sizes as an index-keyed map; the generator
// only emits string-keyed maps, so this session state stays a hand-mirrored
// seam projection rather than a generated artifact DTO.
// seam: assets/resource-manager / 分块会话状态，不出 wire
type ChunkState struct {
	SessionID     string
	UserID        string
	UploadKey     string
	TotalSize     int64
	ChunkSize     int64
	Status        string
	Parts         []int32
	PartSizes     map[int32]int64
	ReceivedBytes int64
	ExpiresAt     time.Time
}

// Reservation is one upload admission reservation handed back by the injected
// storagequota port. UploadKey binds it to the upload it was made for; the
// registration path consumes the reservation when the bytes are committed.
// The shape is declared once on the storagequota public contract and aliased
// here so the assets port keeps its own export name.
type Reservation = storagequotaapi.Reservation

// ResolvedURL is one read URL and the instant it stops working. ExpiresAt is
// nil for the legacy direct-link fallback (a stored permanent address with no
// signing token and no expiry); a signed URL carries the non-nil instant it
// stops working.
type ResolvedURL struct {
	URL       string     `json:"url"`
	ExpiresAt *time.Time `json:"expires_at"`
}
