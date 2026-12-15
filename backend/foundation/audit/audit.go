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
	Metadata    map[string]string `json:"metadata,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
}

// Sink is the one method a governance write needs: append one entry inside the
// caller's open transaction. capability/audit.Module satisfies it; a test
// double satisfies it with a few lines.
type Sink interface {
	AppendTx(ctx context.Context, txn tx.Tx, entry Entry) error
}
