package store

import (
	"context"
	"fmt"
	"strings"

	"bashart/backend/foundation/tx"
)

func (s *S) queueInTx(ctx context.Context, txn tx.Tx, userID, sessionID string) (Queue, error) {
	rows, err := txn.Query(ctx, s.sql(`SELECT session_id, user_id, paused, revision, active_run_id, updated_at
 FROM agent_session_queues WHERE session_id=? AND user_id=?`), sessionID, userID)
	if err != nil {
		return Queue{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Queue{}, err
		}
		return Queue{}, ErrNotFound
	}
	var q Queue
	var paused int
	var updated string
	if err := rows.Scan(&q.SessionID, &q.UserID, &paused, &q.Revision, &q.ActiveRunID, &updated); err != nil {
		return Queue{}, err
	}
	q.Paused = paused != 0
	if q.UpdatedAt, err = parseStamp(updated); err != nil {
		return Queue{}, err
	}
	return q, rows.Err()
}

// GetQueue returns the owner's queue control and its non-withdrawn messages.
func (s *S) GetQueue(ctx context.Context, userID, sessionID string) (Queue, []Message, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT session_id, user_id, paused, revision, active_run_id, updated_at
 FROM agent_session_queues WHERE session_id=? AND user_id=?`), sessionID, userID)
	if err != nil {
		return Queue{}, nil, err
	}
	var q Queue
	if rows.Next() {
		var paused int
		var updated string
		if err := rows.Scan(&q.SessionID, &q.UserID, &paused, &q.Revision, &q.ActiveRunID, &updated); err != nil {
			rows.Close()
			return Queue{}, nil, err
		}
		q.Paused = paused != 0
		if q.UpdatedAt, err = parseStamp(updated); err != nil {
			rows.Close()
			return Queue{}, nil, err
		}
	} else {
		if err := rows.Err(); err != nil {
			rows.Close()
			return Queue{}, nil, err
		}
		rows.Close()
		return Queue{}, nil, ErrNotFound
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Queue{}, nil, err
	}
	rows.Close()
	mrows, err := s.db.Query(ctx, s.sql(`SELECT `+messageColumns+` FROM agent_messages
 WHERE session_id=? AND user_id=? AND status <> 'withdrawn' ORDER BY created_at, id`), sessionID, userID)
	if err != nil {
		return Queue{}, nil, err
	}
	defer mrows.Close()
	items := make([]Message, 0)
	for mrows.Next() {
		m, err := scanMessage(mrows)
		if err != nil {
			return Queue{}, nil, err
		}
		items = append(items, m)
	}
	return q, items, mrows.Err()
}

// UpdateQueue pauses/resumes and/or promotes one not-yet-dispatched message
// (queued, or claimed while still waiting to bind a run) with a revision CAS
// on the queue control row; a stale revision is a conflict.
func (s *S) UpdateQueue(ctx context.Context, userID, sessionID string, expectedRevision int64, paused *bool, promoteMessageID string) (Queue, error) {
	// Promoting a message or resuming a paused queue makes queued work
	// dispatchable, so a suspended account may not do either. Pausing stays
	// allowed: stopping work never dispatches it.
	if promoteMessageID != "" || (paused != nil && !*paused) {
		if err := s.requireActiveOwner(ctx, userID); err != nil {
			return Queue{}, err
		}
	}
	var out Queue
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		q, err := s.queueInTx(ctx, txn, userID, sessionID)
		if err != nil {
			return err
		}
		if q.Revision != expectedRevision {
			return ErrConflict
		}
		now := stamp(s.nowUTC())
		newPaused := q.Paused
		if paused != nil {
			newPaused = *paused
		}
		newRev := q.Revision + 1
		if strings.TrimSpace(promoteMessageID) != "" {
			n, err := txn.Exec(ctx, s.sql(`UPDATE agent_messages SET promoted=1, updated_at=?
 WHERE id=? AND session_id=? AND user_id=? AND status IN ('queued','claimed')`), now, promoteMessageID, sessionID, userID)
			if err != nil {
				return err
			}
			if n == 0 {
				return ErrNotFound
			}
		}
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_session_queues SET paused=?, revision=?, updated_at=?
 WHERE session_id=? AND user_id=? AND revision=?`), truth(newPaused), newRev, now, sessionID, userID, q.Revision)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		out = q
		out.Paused = newPaused
		out.Revision = newRev
		out.UpdatedAt = s.nowUTC()
		return nil
	})
	if err != nil {
		return Queue{}, err
	}
	return out, nil
}

// WithdrawMessage withdraws a queued message by revision CAS.
func (s *S) WithdrawMessage(ctx context.Context, userID, sessionID, messageID string, expectedRevision int64) (Queue, error) {
	var out Queue
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		q, err := s.queueInTx(ctx, txn, userID, sessionID)
		if err != nil {
			return err
		}
		if q.Revision != expectedRevision {
			return ErrConflict
		}
		m, err := s.getMessageQuery(ctx, txn, userID, messageID)
		if err != nil {
			return err
		}
		if m.SessionID != sessionID {
			return ErrNotFound
		}
		if m.Status != "queued" {
			return fmt.Errorf("%w: message is %s", ErrConflict, m.Status)
		}
		now := stamp(s.nowUTC())
		newRev := q.Revision + 1
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_messages SET status='withdrawn', withdrawn_at=?, updated_at=?, revision=?
 WHERE id=? AND user_id=? AND session_id=? AND status='queued'`), now, now, newRev, messageID, userID, sessionID)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		n, err = txn.Exec(ctx, s.sql(`UPDATE agent_session_queues SET revision=?, updated_at=?
 WHERE session_id=? AND user_id=? AND revision=?`), newRev, now, sessionID, userID, q.Revision)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		out = q
		out.Revision = newRev
		out.UpdatedAt = s.nowUTC()
		return nil
	})
	if err != nil {
		return Queue{}, err
	}
	return out, nil
}

// EditQueuedMessage changes a queued message's text under a revision CAS.
func (s *S) EditQueuedMessage(ctx context.Context, userID, sessionID, messageID, text string, expectedRevision int64) (Message, error) {
	if strings.TrimSpace(text) == "" {
		return Message{}, fmt.Errorf("%w: message text is required", ErrInvalid)
	}
	var out Message
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		q, err := s.queueInTx(ctx, txn, userID, sessionID)
		if err != nil {
			return err
		}
		if q.Revision != expectedRevision {
			return ErrConflict
		}
		m, err := s.getMessageQuery(ctx, txn, userID, messageID)
		if err != nil {
			return err
		}
		if m.SessionID != sessionID {
			return ErrNotFound
		}
		if m.Status != "queued" {
			return fmt.Errorf("%w: message is %s", ErrConflict, m.Status)
		}
		now := stamp(s.nowUTC())
		newRev := q.Revision + 1
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_messages SET text=?, updated_at=?, revision=?
 WHERE id=? AND user_id=? AND session_id=? AND status='queued'`), text, now, newRev, messageID, userID, sessionID)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		n, err = txn.Exec(ctx, s.sql(`UPDATE agent_session_queues SET revision=?, updated_at=?
 WHERE session_id=? AND user_id=? AND revision=?`), newRev, now, sessionID, userID, q.Revision)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		out, err = s.getMessageQuery(ctx, txn, userID, messageID)
		return err
	})
	if err != nil {
		return Message{}, err
	}
	return out, nil
}

// ClaimQueuedMessage moves one queued message to claimed with the revision
// CAS. A paused queue rejects a normal claim; only an explicitly promoted
// message is allowed through while paused.
func (s *S) ClaimQueuedMessage(ctx context.Context, userID, sessionID, messageID string, expectedRevision int64) (Message, error) {
	// Claiming is the durable entry into dispatch: a suspended account may not
	// turn queued work into claimed work. The queued row stays untouched.
	if err := s.requireActiveOwner(ctx, userID); err != nil {
		return Message{}, err
	}
	var out Message
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		q, err := s.queueInTx(ctx, txn, userID, sessionID)
		if err != nil {
			return err
		}
		if q.Revision != expectedRevision {
			return ErrConflict
		}
		m, err := s.getMessageQuery(ctx, txn, userID, messageID)
		if err != nil {
			return err
		}
		if m.SessionID != sessionID {
			return ErrNotFound
		}
		if m.Status != "queued" {
			return fmt.Errorf("%w: message is %s", ErrConflict, m.Status)
		}
		if q.Paused && !m.Promoted {
			return ErrQueuePaused
		}
		now := s.nowUTC()
		nowStr := stamp(now)
		newRev := q.Revision + 1
		n, err := txn.Exec(ctx, s.sql(`UPDATE agent_messages SET status='claimed', claimed_at=?, updated_at=?, revision=?
 WHERE id=? AND user_id=? AND session_id=? AND status='queued'`), nowStr, nowStr, newRev, messageID, userID, sessionID)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		n, err = txn.Exec(ctx, s.sql(`UPDATE agent_session_queues SET revision=?, updated_at=?
 WHERE session_id=? AND user_id=? AND revision=?`), newRev, nowStr, sessionID, userID, q.Revision)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		out = m
		out.Status = "claimed"
		out.Revision = newRev
		out.ClaimedAt = &now
		out.UpdatedAt = now
		return nil
	})
	if err != nil {
		return Message{}, err
	}
	return out, nil
}
