package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/foundation/tx"
)

// Receipt is one receipt-journal row. OperationKey is the stable operation id;
// intent is written before the owner domain is called and the same key finds
// the result after a crash between the side effect and the receipt update.
type Receipt struct {
	OperationKey  string
	OwnerUserID   string
	RunID         string
	CallID        string
	ToolName      string
	ToolVersion   int
	RequestDigest string
	Status        string
	IntentJSON    string
	ResultJSON    string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

const receiptColumns = `operation_key, owner_user_id, run_id, call_id, tool_name, tool_version,
 request_digest, status, intent_json, result_json, created_at, updated_at`

func scanReceipt(sc scanner) (Receipt, error) {
	var r Receipt
	var created, updated string
	err := sc.Scan(&r.OperationKey, &r.OwnerUserID, &r.RunID, &r.CallID, &r.ToolName, &r.ToolVersion,
		&r.RequestDigest, &r.Status, &r.IntentJSON, &r.ResultJSON, &created, &updated)
	if err != nil {
		return Receipt{}, err
	}
	if r.CreatedAt, err = parseStamp(created); err != nil {
		return Receipt{}, err
	}
	if r.UpdatedAt, err = parseStamp(updated); err != nil {
		return Receipt{}, err
	}
	return r, nil
}

func (s *S) getReceiptQuery(ctx context.Context, q queryer, userID, key string) (Receipt, error) {
	rows, err := q.Query(ctx, s.sql(`SELECT `+receiptColumns+` FROM agent_receipts WHERE operation_key=? AND owner_user_id=?`), key, userID)
	if err != nil {
		return Receipt{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Receipt{}, err
		}
		return Receipt{}, ErrNotFound
	}
	r, err := scanReceipt(rows)
	if err != nil {
		return Receipt{}, err
	}
	return r, rows.Err()
}

// GetReceipt returns the owner's receipt (another account = not found).
func (s *S) GetReceipt(ctx context.Context, userID, key string) (Receipt, error) {
	return s.getReceiptQuery(ctx, s.db, userID, key)
}

// BeginReceipt writes the intent row before any side effect. If the same
// operation key already exists with the same request identity, it returns that
// row with created=false and the caller must reconcile it (never blind-dispatch
// again when the result is unknown). A different request digest on the same
// key is a conflict.
func (s *S) BeginReceipt(ctx context.Context, in Receipt) (Receipt, bool, error) {
	if strings.TrimSpace(in.OperationKey) == "" || strings.TrimSpace(in.OwnerUserID) == "" ||
		strings.TrimSpace(in.RunID) == "" || strings.TrimSpace(in.CallID) == "" ||
		strings.TrimSpace(in.ToolName) == "" || in.ToolVersion < 1 ||
		strings.TrimSpace(in.RequestDigest) == "" {
		return Receipt{}, false, fmt.Errorf("%w: receipt intent fields are required", ErrInvalid)
	}
	var out Receipt
	created := false
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		existing, err := s.getReceiptQuery(ctx, txn, in.OwnerUserID, in.OperationKey)
		if err == nil {
			if !sameReceiptRequest(existing, in) {
				return fmt.Errorf("%w: receipt operation key reused for a different request", ErrConflict)
			}
			out = existing
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		// The same (run, call) may not appear under a different operation key.
		rows, err := txn.Query(ctx, s.sql(`SELECT operation_key FROM agent_receipts WHERE run_id=? AND call_id=?`), in.RunID, in.CallID)
		if err != nil {
			return err
		}
		taken := false
		if rows.Next() {
			taken = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if taken {
			return fmt.Errorf("%w: run/call already has a receipt under another operation key", ErrConflict)
		}
		now := stamp(s.nowUTC())
		intent := in.IntentJSON
		if strings.TrimSpace(intent) == "" {
			intent = "{}"
		}
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_receipts
 (operation_key, owner_user_id, run_id, call_id, tool_name, tool_version, request_digest,
  status, intent_json, result_json, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`),
			in.OperationKey, in.OwnerUserID, in.RunID, in.CallID, in.ToolName, in.ToolVersion,
			in.RequestDigest, "intent", intent, "", now, now); err != nil {
			return fmt.Errorf("agent/store: insert receipt intent: %w", err)
		}
		out = Receipt{
			OperationKey: in.OperationKey, OwnerUserID: in.OwnerUserID, RunID: in.RunID, CallID: in.CallID,
			ToolName: in.ToolName, ToolVersion: in.ToolVersion, RequestDigest: in.RequestDigest,
			Status: "intent", IntentJSON: intent,
		}
		created = true
		return nil
	})
	if err != nil {
		// A concurrent BeginReceipt with the same operation key may have won:
		// read the durable row and answer as its idempotent replay.
		if existing, gerr := s.GetReceipt(ctx, in.OwnerUserID, in.OperationKey); gerr == nil {
			if !sameReceiptRequest(existing, in) {
				return Receipt{}, false, fmt.Errorf("%w: receipt operation key reused for a different request", ErrConflict)
			}
			return existing, false, nil
		}
		return Receipt{}, false, err
	}
	if created {
		// Re-read to return canonical timestamps.
		r, err := s.GetReceipt(ctx, in.OwnerUserID, in.OperationKey)
		return r, true, err
	}
	return out, false, nil
}

// sameReceiptRequest reports whether an existing receipt was minted for the
// exact same request identity: owner, run, call, tool version and args digest.
func sameReceiptRequest(existing, in Receipt) bool {
	return existing.OwnerUserID == in.OwnerUserID && existing.RunID == in.RunID &&
		existing.CallID == in.CallID && existing.ToolName == in.ToolName &&
		existing.ToolVersion == in.ToolVersion && existing.RequestDigest == in.RequestDigest
}

// CompleteReceipt stores the owner-domain result for an intent row. A repeated
// completion returns the first stored result (idempotent); a failed receipt
// cannot be silently completed.
func (s *S) CompleteReceipt(ctx context.Context, userID, key, resultJSON string) (Receipt, error) {
	var out Receipt
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		r, err := s.getReceiptQuery(ctx, txn, userID, key)
		if err != nil {
			return err
		}
		switch r.Status {
		case "succeeded":
			out = r
			return nil
		case "failed":
			return fmt.Errorf("%w: receipt is failed", ErrConflict)
		}
		now := stamp(s.nowUTC())
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_receipts SET status='succeeded', result_json=?, updated_at=?
 WHERE operation_key=? AND owner_user_id=? AND status='intent'`), resultJSON, now, key, userID)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		out, err = s.getReceiptQuery(ctx, txn, userID, key)
		return err
	})
	if err != nil {
		return Receipt{}, err
	}
	return out, nil
}

// FailReceipt records an explicit terminal failure. A succeeded receipt is
// immutable; an already failed one is returned as-is.
func (s *S) FailReceipt(ctx context.Context, userID, key, resultJSON string) (Receipt, error) {
	var out Receipt
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		r, err := s.getReceiptQuery(ctx, txn, userID, key)
		if err != nil {
			return err
		}
		if r.Status == "failed" {
			out = r
			return nil
		}
		if r.Status == "succeeded" {
			return fmt.Errorf("%w: receipt already succeeded", ErrConflict)
		}
		now := stamp(s.nowUTC())
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_receipts SET status='failed', result_json=?, updated_at=?
 WHERE operation_key=? AND owner_user_id=? AND status='intent'`), resultJSON, now, key, userID)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		out, err = s.getReceiptQuery(ctx, txn, userID, key)
		return err
	})
	if err != nil {
		return Receipt{}, err
	}
	return out, nil
}

// ListPendingReceipts returns the owner's intent (not yet succeeded/failed)
// receipts for a run, ordered by creation.
func (s *S) ListPendingReceipts(ctx context.Context, userID, runID string) ([]Receipt, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+receiptColumns+` FROM agent_receipts
 WHERE owner_user_id=? AND run_id=? AND status='intent' ORDER BY created_at, operation_key`), userID, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Receipt, 0)
	for rows.Next() {
		r, err := scanReceipt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
