package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"bashart/backend/foundation/tx"
)

func titleFromText(text string) string {
	t := strings.Join(strings.Fields(text), " ")
	r := []rune(t)
	if len(r) > 60 {
		r = r[:60]
	}
	if len(r) == 0 {
		return "untitled"
	}
	return string(r)
}

func (s *S) queueRevisionTx(ctx context.Context, txn tx.Tx, userID, sessionID string) (bool, int64, error) {
	rows, err := txn.Query(ctx, s.sql(`SELECT paused, revision FROM agent_session_queues WHERE session_id=? AND user_id=?`), sessionID, userID)
	if err != nil {
		return false, 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return false, 0, err
		}
		return false, 0, ErrNotFound
	}
	var paused int
	var rev int64
	if err := rows.Scan(&paused, &rev); err != nil {
		return false, 0, err
	}
	return paused != 0, rev, rows.Err()
}

// SendFirst is the atomic send transaction (T07): idempotency lookup/replay,
// optional session+queue creation on the first send, message insert and the
// queue revision CAS all commit or roll back together. It never inserts a Run;
// scheduling after commit is the caller's separate step.
func (s *S) SendFirst(ctx context.Context, in SendInput) (SendOutput, error) {
	if strings.TrimSpace(in.UserID) == "" || strings.TrimSpace(in.IdempotencyKey) == "" ||
		strings.TrimSpace(in.Fingerprint) == "" || strings.TrimSpace(in.Text) == "" {
		return SendOutput{}, fmt.Errorf("%w: user, idempotency key, fingerprint and text are required", ErrConflict)
	}
	if in.SessionID == "" {
		if strings.TrimSpace(in.ScopeType) == "" || strings.TrimSpace(in.ScopeID) == "" ||
			strings.TrimSpace(in.DefinitionID) == "" || in.DefinitionVersion < 1 {
			return SendOutput{}, fmt.Errorf("%w: first send requires scope and definition binding", ErrConflict)
		}
	}
	// A committed send replays from its durable receipt even after the account
	// was suspended: a replay creates nothing new. A new first send or
	// continuation needs the trusted active-owner gate before any row is written.
	if replay, ok, err := s.LookupSendReplay(ctx, in.UserID, in.IdempotencyKey, in.Fingerprint); err != nil {
		return SendOutput{}, err
	} else if ok {
		return replay, nil
	}
	if err := s.requireActiveOwner(ctx, in.UserID); err != nil {
		return SendOutput{}, err
	}
	var out SendOutput
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		// 1. Idempotency check inside the same transaction.
		rows, err := txn.Query(ctx, s.sql(`SELECT fingerprint, session_id, message_id, revision
 FROM agent_send_requests WHERE user_id=? AND idempotency_key=?`), in.UserID, in.IdempotencyKey)
		if err != nil {
			return err
		}
		var storedFP, sid, mid string
		var rev int64
		found := false
		if rows.Next() {
			found = true
			if err := rows.Scan(&storedFP, &sid, &mid, &rev); err != nil {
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
			if storedFP != in.Fingerprint {
				return fmt.Errorf("%w", ErrIdempotencyReuse)
			}
			out = SendOutput{SessionID: sid, MessageID: mid, Revision: rev, Replayed: true}
			return nil
		}

		now := s.nowUTC()
		nowStr := stamp(now)
		sessionID := in.SessionID
		if sessionID == "" {
			// First send: session + queue control + message + idempotency key in
			// this one transaction; no Run is created.
			newSessionID, err := s.newID()
			if err != nil {
				return err
			}
			sessionID = newSessionID
			title := in.Title
			if strings.TrimSpace(title) == "" {
				title = titleFromText(in.Text)
			}
			if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_sessions
 (id, user_id, scope_type, scope_id, definition_id, definition_version, title, status,
  created_at, updated_at, archived_at, deleted_at)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`),
				sessionID, in.UserID, in.ScopeType, in.ScopeID, in.DefinitionID, in.DefinitionVersion,
				title, "active", nowStr, nowStr, nil, nil); err != nil {
				return fmt.Errorf("agent/store: insert first-send session: %w", err)
			}
			if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_session_queues
 (session_id, user_id, paused, revision, active_run_id, updated_at) VALUES (?,?,?,?,?,?)`),
				sessionID, in.UserID, 0, 0, "", nowStr); err != nil {
				return fmt.Errorf("agent/store: insert first-send queue: %w", err)
			}
		} else {
			sess, err := s.liveSessionTx(ctx, txn, in.UserID, sessionID)
			if err != nil {
				return err
			}
			if sess.Status != "active" {
				return fmt.Errorf("%w: session is %s", ErrConflict, sess.Status)
			}
			if in.ScopeType != "" && (in.ScopeType != sess.ScopeType || in.ScopeID != sess.ScopeID) {
				return fmt.Errorf("%w: scope does not match the session", ErrConflict)
			}
			// 续聊保留原绑定: a continuation may not silently switch to another
			// definition version.
			if in.DefinitionID != "" && (in.DefinitionID != sess.DefinitionID || in.DefinitionVersion != sess.DefinitionVersion) {
				return fmt.Errorf("%w: definition does not match the session binding", ErrConflict)
			}
		}

		// 2. Queue revision CAS + message insert.
		_, currentRev, err := s.queueRevisionTx(ctx, txn, in.UserID, sessionID)
		if err != nil {
			return err
		}
		newRev := currentRev + 1
		msgID, err := s.newID()
		if err != nil {
			return err
		}
		selections := in.SelectionsJSON
		if strings.TrimSpace(selections) == "" {
			selections = "[]"
		}
		skillIDs := in.SkillIDsJSON
		if strings.TrimSpace(skillIDs) == "" {
			skillIDs = "[]"
		}
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_messages
 (id, session_id, user_id, text, selections_json, model_id, skill_ids_json, budget_microcredits,
  status, mode, revision, promoted, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
			msgID, sessionID, in.UserID, in.Text, selections, in.ModelID, skillIDs, in.BudgetMicrocredits,
			"queued", in.Mode, newRev, 0, nowStr, nowStr); err != nil {
			return fmt.Errorf("agent/store: insert send message: %w", err)
		}
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_session_queues SET revision=?, updated_at=?
 WHERE session_id=? AND user_id=? AND revision=?`), newRev, nowStr, sessionID, in.UserID, currentRev)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		if _, err := txn.Exec(ctx, s.sql(`UPDATE agent_sessions SET updated_at=? WHERE id=? AND user_id=?`),
			nowStr, sessionID, in.UserID); err != nil {
			return err
		}
		// 3. Idempotency record is committed with the message.
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_send_requests
 (user_id, idempotency_key, fingerprint, session_id, message_id, run_id, revision, created_at)
 VALUES (?,?,?,?,?,?,?,?)`),
			in.UserID, in.IdempotencyKey, in.Fingerprint, sessionID, msgID, "", newRev, nowStr); err != nil {
			return fmt.Errorf("agent/store: insert send idempotency: %w", err)
		}
		out = SendOutput{SessionID: sessionID, MessageID: msgID, Revision: newRev}
		return nil
	})
	if err != nil {
		// A concurrent request for the same (owner, idempotency key) may have
		// committed while this transaction was losing the unique insert. Read
		// the durable record after rollback and answer as its replay.
		if replay, ok, lookupErr := s.lookupSendRequest(ctx, in.UserID, in.IdempotencyKey); lookupErr == nil && ok {
			if replay.fingerprint != in.Fingerprint {
				return SendOutput{}, fmt.Errorf("%w", ErrIdempotencyReuse)
			}
			return SendOutput{SessionID: replay.sessionID, MessageID: replay.messageID, Revision: replay.revision, Replayed: true}, nil
		}
		return SendOutput{}, err
	}
	return out, nil
}

type sendRequestRecord struct {
	fingerprint string
	sessionID   string
	messageID   string
	revision    int64
}

func (s *S) lookupSendRequest(ctx context.Context, userID, key string) (sendRequestRecord, bool, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT fingerprint, session_id, message_id, revision
 FROM agent_send_requests WHERE user_id=? AND idempotency_key=?`), userID, key)
	if err != nil {
		return sendRequestRecord{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return sendRequestRecord{}, false, rows.Err()
	}
	var rec sendRequestRecord
	if err := rows.Scan(&rec.fingerprint, &rec.sessionID, &rec.messageID, &rec.revision); err != nil {
		return sendRequestRecord{}, false, err
	}
	return rec, true, rows.Err()
}

// LookupSendReplay answers a retry of a committed send without resolving the
// definition or authorizing a new write again. The idempotency key is scoped by
// owner; the same key with a different body is ErrIdempotencyReuse. When no
// record exists the caller proceeds to create the first send.
func (s *S) LookupSendReplay(ctx context.Context, userID, key, fingerprint string) (SendOutput, bool, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(key) == "" || strings.TrimSpace(fingerprint) == "" {
		return SendOutput{}, false, fmt.Errorf("%w: owner, idempotency key and fingerprint are required", ErrInvalid)
	}
	rec, ok, err := s.lookupSendRequest(ctx, userID, key)
	if err != nil || !ok {
		return SendOutput{}, false, err
	}
	if rec.fingerprint != fingerprint {
		return SendOutput{}, false, fmt.Errorf("%w", ErrIdempotencyReuse)
	}
	return SendOutput{SessionID: rec.sessionID, MessageID: rec.messageID, Revision: rec.revision, Replayed: true}, true, nil
}

// GetMessage returns one message for its owner (wrong owner = not found).
func (s *S) GetMessage(ctx context.Context, userID, id string) (Message, error) {
	return s.getMessageQuery(ctx, s.db, userID, id)
}

type queryer interface {
	Query(ctx context.Context, statement string, args ...any) (tx.Rows, error)
}

const messageColumns = `id, session_id, user_id, text, selections_json, model_id, skill_ids_json,
 budget_microcredits, status, mode, revision, promoted, created_at, updated_at,
 claimed_at, completed_at, withdrawn_at`

func scanMessage(sc scanner) (Message, error) {
	var m Message
	var created, updated string
	var claimed, completed, withdrawn sql.NullString
	var promoted int
	err := sc.Scan(&m.ID, &m.SessionID, &m.UserID, &m.Text, &m.SelectionsJSON, &m.ModelID,
		&m.SkillIDsJSON, &m.BudgetMicrocredits, &m.Status, &m.Mode, &m.Revision, &promoted,
		&created, &updated, &claimed, &completed, &withdrawn)
	if err != nil {
		return Message{}, err
	}
	m.Promoted = promoted != 0
	if m.CreatedAt, err = parseStamp(created); err != nil {
		return Message{}, err
	}
	if m.UpdatedAt, err = parseStamp(updated); err != nil {
		return Message{}, err
	}
	if m.ClaimedAt, err = parseNullableStamp(claimed); err != nil {
		return Message{}, err
	}
	if m.CompletedAt, err = parseNullableStamp(completed); err != nil {
		return Message{}, err
	}
	if m.WithdrawnAt, err = parseNullableStamp(withdrawn); err != nil {
		return Message{}, err
	}
	return m, nil
}

func (s *S) getMessageQuery(ctx context.Context, q queryer, userID, id string) (Message, error) {
	rows, err := q.Query(ctx, s.sql(`SELECT `+messageColumns+` FROM agent_messages WHERE id=? AND user_id=?`), id, userID)
	if err != nil {
		return Message{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Message{}, err
		}
		return Message{}, ErrNotFound
	}
	m, err := scanMessage(rows)
	if err != nil {
		return Message{}, err
	}
	return m, rows.Err()
}
