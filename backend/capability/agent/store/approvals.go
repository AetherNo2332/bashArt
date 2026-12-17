package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"bashart/backend/foundation/tx"
)

// Approval is one approval ledger row. BindingDigest is minted from the pure
// approval.Binding rules by the caller; the store freezes every bound field.
type Approval struct {
	ID                string
	OwnerUserID       string
	RunID             string
	OperationID       string
	TargetKind        string
	TargetID          string
	DefinitionID      string
	DefinitionVersion int
	ToolName          string
	ToolVersion       int
	CallDigest        string
	BindingDigest     string
	Summary           string
	Status            string
	RequestedAt       time.Time
	ExpiresAt         time.Time
	DecidedAt         *time.Time
	DecidedBy         string
	UpdatedAt         time.Time
}

const approvalColumns = `id, owner_user_id, run_id, operation_id, target_kind, target_id,
 definition_id, definition_version, tool_name, tool_version, call_digest, binding_digest,
 summary, status, requested_at, expires_at, decided_at, decided_by, updated_at`

func scanApproval(sc scanner) (Approval, error) {
	var a Approval
	var requested, expires, updated string
	var decided sql.NullString
	err := sc.Scan(&a.ID, &a.OwnerUserID, &a.RunID, &a.OperationID, &a.TargetKind, &a.TargetID,
		&a.DefinitionID, &a.DefinitionVersion, &a.ToolName, &a.ToolVersion, &a.CallDigest,
		&a.BindingDigest, &a.Summary, &a.Status, &requested, &expires, &decided, &a.DecidedBy, &updated)
	if err != nil {
		return Approval{}, err
	}
	if a.RequestedAt, err = parseStamp(requested); err != nil {
		return Approval{}, err
	}
	if a.ExpiresAt, err = parseStamp(expires); err != nil {
		return Approval{}, err
	}
	if a.UpdatedAt, err = parseStamp(updated); err != nil {
		return Approval{}, err
	}
	if a.DecidedAt, err = parseNullableStamp(decided); err != nil {
		return Approval{}, err
	}
	return a, nil
}

func validateApproval(a Approval) error {
	if strings.TrimSpace(a.ID) == "" || strings.TrimSpace(a.OwnerUserID) == "" ||
		strings.TrimSpace(a.RunID) == "" || strings.TrimSpace(a.OperationID) == "" ||
		strings.TrimSpace(a.TargetKind) == "" || strings.TrimSpace(a.TargetID) == "" ||
		strings.TrimSpace(a.DefinitionID) == "" || a.DefinitionVersion < 1 ||
		strings.TrimSpace(a.ToolName) == "" || a.ToolVersion < 1 ||
		strings.TrimSpace(a.CallDigest) == "" || strings.TrimSpace(a.BindingDigest) == "" {
		return fmt.Errorf("%w: approval binding fields are required", ErrInvalid)
	}
	if a.ExpiresAt.IsZero() {
		return fmt.Errorf("%w: expires_at is required", ErrInvalid)
	}
	return nil
}

// CreateApproval records one pending approval. (run_id, operation_id) is the
// unique operation slot; repeating it is a conflict (the caller must read the
// existing approval instead of creating a second one).
func (s *S) CreateApproval(ctx context.Context, a Approval) (Approval, error) {
	if err := validateApproval(a); err != nil {
		return Approval{}, err
	}
	now := s.nowUTC()
	if a.Status == "" {
		a.Status = "pending"
	}
	if a.RequestedAt.IsZero() {
		a.RequestedAt = now
	}
	if a.UpdatedAt.IsZero() {
		a.UpdatedAt = a.RequestedAt
	}
	if _, err := s.db.Exec(ctx, s.sql(`INSERT INTO agent_approvals
 (id, owner_user_id, run_id, operation_id, target_kind, target_id, definition_id,
  definition_version, tool_name, tool_version, call_digest, binding_digest, summary,
  status, requested_at, expires_at, decided_at, decided_by, updated_at)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
		a.ID, a.OwnerUserID, a.RunID, a.OperationID, a.TargetKind, a.TargetID, a.DefinitionID,
		a.DefinitionVersion, a.ToolName, a.ToolVersion, a.CallDigest, a.BindingDigest, a.Summary,
		a.Status, stamp(a.RequestedAt), stamp(a.ExpiresAt), nil, "", stamp(a.UpdatedAt)); err != nil {
		return Approval{}, fmt.Errorf("%w: create approval: %v", ErrConflict, err)
	}
	return s.GetApproval(ctx, a.OwnerUserID, a.ID)
}

func (s *S) getApprovalQuery(ctx context.Context, q queryer, userID, id string) (Approval, error) {
	rows, err := q.Query(ctx, s.sql(`SELECT `+approvalColumns+` FROM agent_approvals WHERE id=? AND owner_user_id=?`), id, userID)
	if err != nil {
		return Approval{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Approval{}, err
		}
		return Approval{}, ErrNotFound
	}
	a, err := scanApproval(rows)
	if err != nil {
		return Approval{}, err
	}
	return a, rows.Err()
}

// GetApproval reads only the owner's approval (another account = not found).
func (s *S) GetApproval(ctx context.Context, userID, id string) (Approval, error) {
	return s.getApprovalQuery(ctx, s.db, userID, id)
}

// DecideApproval records one approve/deny decision. Repeating the same decision
// is idempotent and returns the decided approval without a second decision row;
// a conflicting later decision is refused. An expired pending approval is
// marked expired and refused. Wrong-owner decisions are not found.
func (s *S) DecideApproval(ctx context.Context, userID, approvalID, decision, idempotencyKey string) (Approval, error) {
	if decision != "approve" && decision != "deny" {
		return Approval{}, fmt.Errorf("%w: decision must be approve or deny", ErrInvalid)
	}
	if strings.TrimSpace(idempotencyKey) == "" {
		return Approval{}, fmt.Errorf("%w: idempotency key is required", ErrInvalid)
	}
	var out Approval
	expiredNow := false
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		// Existing decision? Replay returns the same decided approval.
		rows, err := txn.Query(ctx, s.sql(`SELECT owner_user_id, decision FROM agent_approval_decisions WHERE approval_id=?`), approvalID)
		if err != nil {
			return err
		}
		existingOwner, existingDecision := "", ""
		found := false
		if rows.Next() {
			found = true
			if err := rows.Scan(&existingOwner, &existingDecision); err != nil {
				rows.Close()
				return err
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if found {
			if existingOwner != userID {
				return ErrNotFound
			}
			if existingDecision != decision {
				return fmt.Errorf("%w: approval already decided %s", ErrConflict, existingDecision)
			}
			out, err = s.getApprovalQuery(ctx, txn, userID, approvalID)
			return err
		}

		a, err := s.getApprovalQuery(ctx, txn, userID, approvalID)
		if err != nil {
			return err
		}
		if a.Status != "pending" {
			switch a.Status {
			case "expired":
				return ErrApprovalExpired
			case "denied":
				return ErrApprovalDenied
			default:
				return fmt.Errorf("%w: approval status %s", ErrConflict, a.Status)
			}
		}
		now := s.nowUTC()
		if !a.ExpiresAt.After(now) {
			n, err := txn.Exec(ctx, s.sql(`UPDATE agent_approvals SET status='expired', updated_at=?
 WHERE id=? AND owner_user_id=? AND status='pending'`), stamp(now), approvalID, userID)
			if err != nil {
				return err
			}
			if n != 1 {
				return ErrConflict
			}
			// Commit the expired marker, then report the refusal outside the
			// transaction (returning an error here would roll the marker back).
			expiredNow = true
			return nil
		}
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_approval_decisions
 (approval_id, owner_user_id, decision, idempotency_key, decided_at) VALUES (?,?,?,?,?)`),
			approvalID, userID, decision, idempotencyKey, stamp(now)); err != nil {
			return fmt.Errorf("%w: record decision: %v", ErrConflict, err)
		}
		newStatus := "approved"
		if decision == "deny" {
			newStatus = "denied"
		}
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_approvals SET status=?, decided_at=?, decided_by=?, updated_at=?
 WHERE id=? AND owner_user_id=? AND status='pending'`),
			newStatus, stamp(now), userID, stamp(now), approvalID, userID)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		out, err = s.getApprovalQuery(ctx, txn, userID, approvalID)
		return err
	})
	if err != nil {
		// A concurrent identical decision may have committed first: replay it.
		if owner, dec, ok, lookupErr := s.lookupDecision(ctx, approvalID); lookupErr == nil && ok &&
			owner == userID && dec == decision {
			if a, gerr := s.GetApproval(ctx, userID, approvalID); gerr == nil {
				return a, nil
			}
		}
		return Approval{}, err
	}
	if expiredNow {
		return Approval{}, ErrApprovalExpired
	}
	return out, nil
}

func (s *S) lookupDecision(ctx context.Context, approvalID string) (owner, decision string, ok bool, err error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT owner_user_id, decision FROM agent_approval_decisions WHERE approval_id=?`), approvalID)
	if err != nil {
		return "", "", false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return "", "", false, rows.Err()
	}
	if err := rows.Scan(&owner, &decision); err != nil {
		return "", "", false, err
	}
	return owner, decision, true, rows.Err()
}

// CheckApproval is the store-side execution gate: only the owner's approved,
// unexpired decision bound to exactly this binding digest may proceed.
func (s *S) CheckApproval(ctx context.Context, userID, approvalID, bindingDigest string, now time.Time) (Approval, error) {
	a, err := s.GetApproval(ctx, userID, approvalID)
	if err != nil {
		return Approval{}, err
	}
	if a.BindingDigest != bindingDigest {
		return Approval{}, ErrApprovalMismatch
	}
	switch a.Status {
	case "approved":
		if !a.ExpiresAt.After(now) {
			return Approval{}, ErrApprovalExpired
		}
		if a.DecidedAt == nil {
			return Approval{}, ErrApprovalMismatch
		}
		return a, nil
	case "denied":
		return Approval{}, ErrApprovalDenied
	case "expired":
		return Approval{}, ErrApprovalExpired
	case "pending":
		return Approval{}, ErrApprovalPending
	default:
		// Any other status (for example a revoked/canceled approval) fails
		// closed as a denial instead of looking like a pending approval that
		// the worker would poll forever.
		return Approval{}, ErrApprovalDenied
	}
}

// ListRunApprovals returns the owner's approvals for a run (newest first).
func (s *S) ListRunApprovals(ctx context.Context, userID, runID string) ([]Approval, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+approvalColumns+` FROM agent_approvals
 WHERE owner_user_id=? AND run_id=? ORDER BY requested_at, id`), userID, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Approval, 0)
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
