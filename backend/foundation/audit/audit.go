// Package audit carries the pure entry shape of the administrative audit ledger
// and the minimal transactional sink a governance write needs. It lives in
// foundation so a capability's api/ contract can name the sink without importing
// another capability's api package (G2), while capability/audit/api aliases
// Entry and keeps the full Recorder contract.
package audit

import (
	"context"
	"time"

	"bashart/backend/foundation/tx"
)

// Vocabularies of the administrative audit ledger (2026-12-24 admin ruling
// C1/X3). foundation/audit is the single source for target_type, result and
// metadata keys; every owner package declares its own action constants in its
// own api/ and references these constants — a bare literal at an audit write
// site is a violation (guard G5-AUDIT-VOCAB).
const (
	// TargetTypeIdentityUser is the target type for account-level events.
	TargetTypeIdentityUser = "identity_user"
	// TargetTypeIdentitySession is the target type for session-level events.
	TargetTypeIdentitySession = "identity_session"

	// ResultSuccess and ResultFailure are the only result values of an audit
	// entry. Mail delivery outcomes (sent/failed/skipped) stay in the mail log
	// and never enter the audit ledger.
	ResultSuccess = "success"
	ResultFailure = "failure"

	// Frozen metadata keys. A write site may only use these keys (and only
	// when the value is not a first-class filter field). The failure reason
	// lives in Entry.Reason, not in metadata.
	MetadataIP         = "ip"
	MetadataUserAgent  = "user_agent"
	MetadataSessionRef = "session_ref"
	MetadataMethod     = "method"
	MetadataResult     = "result"
)

// Entry is one audit record.
type Entry struct {
	ID          string            `json:"id"`
	ActorUserID string            `json:"actor_user_id"`
	Action      string            `json:"action"`
	TargetType  string            `json:"target_type"`
	TargetID    string            `json:"target_id"`
	Summary     string            `json:"summary"`
	Reason      string            `json:"reason"`
	RequestID   string            `json:"request_id"`
	TraceID     string            `json:"trace_id"`
	// Point-in-time user snapshot columns (2026-12-24 ruling L5, migration
	// 00084_audit). They freeze who the event was about at append time so the
	// read side never joins another domain's user table.
	SnapshotUsername    string            `json:"snapshot_username,omitempty"`
	SnapshotDisplayName string            `json:"snapshot_display_name,omitempty"`
	SnapshotAccount     string            `json:"snapshot_account,omitempty"`
	Metadata            map[string]string `json:"metadata,omitempty"`
	CreatedAt           time.Time         `json:"created_at"`
}

// Sink is the one method a governance write needs: append one entry inside the
// caller's open transaction. capability/audit.Module satisfies it; a test
// double satisfies it with a few lines.
type Sink interface {
	AppendTx(ctx context.Context, txn tx.Tx, entry Entry) error
}
