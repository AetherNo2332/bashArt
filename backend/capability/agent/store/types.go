// Package store is the SQL adapter of capability/agent: sessions, queue
// messages, runs/snapshots/events, approvals, receipts and memories. It owns
// every agent_* table and is the only place that opens an agent transaction.
package store

import "time"

// Session is one durable conversation record.
type Session struct {
	ID                string
	UserID            string
	ScopeType         string
	ScopeID           string
	DefinitionID      string
	DefinitionVersion int
	Title             string
	Status            string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	ArchivedAt        *time.Time
	DeletedAt         *time.Time
}

// Queue is the session queue control row (revision is the CAS token).
type Queue struct {
	SessionID   string
	UserID      string
	Paused      bool
	Revision    int64
	ActiveRunID string
	UpdatedAt   time.Time
}

// Message is one queued panel message.
type Message struct {
	ID                 string
	SessionID          string
	UserID             string
	Text               string
	SelectionsJSON     string
	ModelID            string
	SkillIDsJSON       string
	BudgetMicrocredits int64
	Status             string
	Mode               string
	Revision           int64
	Promoted           bool
	CreatedAt          time.Time
	UpdatedAt          time.Time
	ClaimedAt          *time.Time
	CompletedAt        *time.Time
	WithdrawnAt        *time.Time
}

// SendInput is the atomic first-send request. Fingerprint is computed by the
// caller from the immutable body; an idempotent replay must have the same one.
type SendInput struct {
	UserID             string
	ScopeType          string
	ScopeID            string
	SessionID          string
	IdempotencyKey     string
	Fingerprint        string
	Text               string
	SelectionsJSON     string
	ModelID            string
	SkillIDsJSON       string
	BudgetMicrocredits int64
	Mode               string
	DefinitionID       string
	DefinitionVersion  int
	Title              string
}

// SendOutput is the durable result of a send (also returned for a replay).
type SendOutput struct {
	SessionID string
	MessageID string
	Revision  int64
	Replayed  bool
}
