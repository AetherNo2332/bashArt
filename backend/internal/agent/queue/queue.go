// Package queue owns the Agent message queue's cross-process rules: idempotent
// message identity, request fingerprints, replay checks, retry backoff and the
// dispatch limit. Persistence and admission stay behind the app adapters.
package queue

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

const (
	// DefaultDispatchLimit is used when a caller passes an out-of-range batch size.
	DefaultDispatchLimit = 64
	// MaxDispatchLimit bounds one dispatch pass so a backlog cannot monopolise a worker.
	MaxDispatchLimit = 100
	// RetryBackoffCap caps exponent growth at 64 seconds.
	RetryBackoffCap = 6
)

// ErrReplayConflict means a replayed idempotency key does not describe the same
// message. Callers must treat it as a conflict, never as a replay hit.
var ErrReplayConflict = errors.New("agent message idempotency conflict")

// NormalizeDispatchLimit clamps a dispatch batch size to the supported range.
func NormalizeDispatchLimit(limit int) int {
	if limit < 1 || limit > MaxDispatchLimit {
		return DefaultDispatchLimit
	}
	return limit
}

// MessageID derives the deterministic queue row ID for an owner and idempotency
// key. It shares the Agent record ID hash: sha256(owner + NUL + key), first 16
// bytes, hex encoded with the caller's prefix.
func MessageID(prefix, owner, key string) string {
	sum := sha256.Sum256([]byte(owner + "\x00" + key))
	return prefix + hex.EncodeToString(sum[:16])
}

// Digest is the stable hex SHA-256 of an already-encoded request body.
func Digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Fingerprint hashes a JSON-encodable value. Encoding errors are returned so a
// caller never stores an empty fingerprint for an unencodable request.
func Fingerprint(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return Digest(raw), nil
}

// MatchReplay verifies that an existing row belongs to the same request. Empty
// fields are a mismatch: an incomplete prior row must not satisfy idempotency.
func MatchReplay(priorFingerprint, priorConversationID, fingerprint, conversationID string) error {
	if priorFingerprint == "" || priorConversationID == "" || fingerprint == "" || conversationID == "" {
		return ErrReplayConflict
	}
	if priorFingerprint != fingerprint || priorConversationID != conversationID {
		return ErrReplayConflict
	}
	return nil
}

// ReceiptDelivery projects the stored status onto the client receipt. A claimed
// row is still presented as queued until its run is created.
func ReceiptDelivery(status string) string {
	if status == "dispatching" {
		return "queued"
	}
	return status
}

// RetryDelay returns the bounded exponential backoff before a failed dispatch is
// retried. Attempts below zero are treated as zero.
func RetryDelay(attempts int) time.Duration {
	if attempts < 0 {
		attempts = 0
	}
	if attempts > RetryBackoffCap {
		attempts = RetryBackoffCap
	}
	return time.Duration(1<<attempts) * time.Second
}

// TaskAdmissionIsCurrent reports whether a deterministic task admission ID still
// belongs to the same run. Empty or mismatched triples fail closed so a retried
// conflicting ID can never bypass admission.
func TaskAdmissionIsCurrent(admissionID, admissionRunID, taskRunID string) bool {
	if admissionID == "" || admissionRunID == "" || taskRunID == "" {
		return false
	}
	return admissionRunID == taskRunID
}
