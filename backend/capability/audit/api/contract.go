// Package api is the only public surface of capability/audit: an append-only
// administrative audit ledger. There is deliberately no update or delete
// operation — the contract makes rewrite impossible to express.
package api

import (
	"context"
	"time"

	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// Recorder appends entries and pages them back. Append-only by construction.
type Recorder interface {
	// Append validates, redacts and writes one entry.
	Append(ctx context.Context, entry Entry) error
	// AppendTx validates, redacts and writes one entry through the caller's
	// open transaction. A failure makes the whole caller transaction roll back.
	AppendTx(ctx context.Context, txn tx.Tx, entry Entry) error
	// Query returns one page plus the total number of matches.
	Query(ctx context.Context, filter Filter) ([]Entry, int64, error)
}

// Entry is one audit record. It is an alias of the neutral foundation shape so
// a governance capability's api/ contract can accept the Sink interface without
// importing another capability's api (G2).
type Entry = auditmodel.Entry

// Vocabulary aliases. foundation/audit is the single source for target_type,
// result and metadata keys; these re-export the same constants so a consumer
// can reference them through this capability's api/ without importing the
// foundation package twice. A write site must reference a constant instead of
// a bare metadata-key or result literal.
const (
	TargetTypeIdentityUser    = auditmodel.TargetTypeIdentityUser
	TargetTypeIdentitySession = auditmodel.TargetTypeIdentitySession

	ResultSuccess = auditmodel.ResultSuccess
	ResultFailure = auditmodel.ResultFailure

	MetadataIP         = auditmodel.MetadataIP
	MetadataUserAgent  = auditmodel.MetadataUserAgent
	MetadataSessionRef = auditmodel.MetadataSessionRef
	MetadataMethod     = auditmodel.MetadataMethod
	MetadataResult     = auditmodel.MetadataResult
)

// Filter is the read-side query. Zero values mean "any".
//
// Metadata key discipline (ruling C1/X3, frozen set): a write site may only
// carry the frozen metadata keys MetadataIP / MetadataUserAgent /
// MetadataSessionRef / MetadataMethod / MetadataResult. The failure reason
// lives in Entry.Reason, never in metadata. The snapshot columns
// (SnapshotUsername / SnapshotDisplayName / SnapshotAccount) are append-time
// redundancy: they freeze who the event was about when the row was written,
// and the read side never joins another domain's user table to derive them.
//
// Result is closed to ResultSuccess / ResultFailure. An outside value is not a
// second result vocabulary: write sites align to the foundation constants.
type Filter struct {
	ActorUserID string
	Action      string
	TargetType  string
	TargetID    string
	Reason      string
	// Result is the authentication outcome recorded in metadata (ResultSuccess /
	// ResultFailure). Zero means any outcome.
	Result string
	// IP, UserAgent and SessionRef are request fingerprint fields carried in
	// metadata; zero values mean any.
	IP         string
	UserAgent  string
	SessionRef string
	// Method is the HTTP method recorded under the metadata MetadataMethod key;
	// zero means any. It matches the stored metadata value exactly.
	Method string
	// Keyword is a substring match over the append-time snapshot columns
	// (SnapshotUsername / SnapshotDisplayName / SnapshotAccount) and the entry
	// Summary. Zero means no keyword filter. Wildcards in the keyword match
	// literally; the surrounding substring match is the intended fuzzy match.
	Keyword string
	// From and To bound the created_at instant range. A zero endpoint is open.
	From   time.Time
	To     time.Time
	Limit  int
	Offset int
}

// MaxPageLimit is the hard read cap: an audit query never streams the whole table.
const MaxPageLimit = 100

// DefaultPageLimit is applied when the caller leaves Limit unset.
const DefaultPageLimit = 50
