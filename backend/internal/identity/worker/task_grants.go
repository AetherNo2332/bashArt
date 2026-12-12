package worker

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	taskGrantPrefix = "task"
	// maxTaskGrantBody bounds the decoded JSON a verifier will buffer. Consumer
	// lists are small routing hints, not a place to smuggle large payloads.
	maxTaskGrantBody = 4096
)

// ErrTaskGrantInvalid is returned for every rejected task-worker grant. The
// cause is deliberately indistinguishable so a caller cannot probe why a token
// failed (bad key, format, signature, or expiry).
var ErrTaskGrantInvalid = errors.New("invalid task worker grant")

// TaskGrant is the worker-facing task claim grant. It is intentionally separate
// from Grant: it never carries a run ID, owner, user, or epoch, and it only
// authorizes claiming tasks for the listed consumer kinds.
type TaskGrant struct {
	WorkerID  string   `json:"workerId"`
	Consumers []string `json:"consumers"`
	Expires   int64    `json:"expires"`
}

// TaskGrants signs and verifies task-worker grants with an HMAC-SHA256 key.
// Signing material is injected by the composition root; this package never
// reads environment variables.
type TaskGrants struct {
	key []byte
	now func() time.Time
}

// NewTaskGrants copies the signing key. A key shorter than 32 bytes can never
// issue or verify a grant.
func NewTaskGrants(key []byte) *TaskGrants {
	return &TaskGrants{key: append([]byte(nil), key...), now: time.Now}
}

// Issue signs one task-worker grant with a task. prefix. Empty workers, empty
// or blank consumers, non-positive TTLs, and short keys fail closed.
func (s *TaskGrants) Issue(workerID string, consumers []string, ttl time.Duration) (string, error) {
	if s == nil || len(s.key) < 32 || ttl <= 0 {
		return "", ErrTaskGrantInvalid
	}
	workerID = strings.TrimSpace(workerID)
	normalized, ok := normalizeTaskGrantConsumers(consumers)
	if workerID == "" || !ok {
		return "", ErrTaskGrantInvalid
	}
	grant := TaskGrant{WorkerID: workerID, Consumers: normalized, Expires: s.now().UTC().Add(ttl).Unix()}
	body, err := json.Marshal(grant)
	if err != nil {
		return "", ErrTaskGrantInvalid
	}
	payload := base64.RawURLEncoding.EncodeToString(body)
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(payload))
	return taskGrantPrefix + "." + payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// Verify checks the task. prefix, HMAC signature, JSON body, worker identity,
// consumer set, and expiry. It returns the grant with consumers normalized
// (trimmed, blanks removed, duplicates dropped in first-seen order).
func (s *TaskGrants) Verify(token string, now time.Time) (TaskGrant, error) {
	if s == nil || len(s.key) < 32 || now.IsZero() {
		return TaskGrant{}, ErrTaskGrantInvalid
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != taskGrantPrefix || parts[1] == "" || parts[2] == "" {
		return TaskGrant{}, ErrTaskGrantInvalid
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return TaskGrant{}, ErrTaskGrantInvalid
	}
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(parts[1]))
	if !hmac.Equal(signature, mac.Sum(nil)) {
		return TaskGrant{}, ErrTaskGrantInvalid
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(body) > maxTaskGrantBody {
		return TaskGrant{}, ErrTaskGrantInvalid
	}
	var grant TaskGrant
	if json.Unmarshal(body, &grant) != nil {
		return TaskGrant{}, ErrTaskGrantInvalid
	}
	workerID := strings.TrimSpace(grant.WorkerID)
	consumers, ok := normalizeTaskGrantConsumers(grant.Consumers)
	if workerID == "" || !ok || grant.Expires <= 0 || grant.Expires <= now.UTC().Unix() {
		return TaskGrant{}, ErrTaskGrantInvalid
	}
	return TaskGrant{WorkerID: workerID, Consumers: consumers, Expires: grant.Expires}, nil
}

// normalizeTaskGrantConsumers trims each consumer and drops duplicates. An
// empty input or any blank entry rejects the whole grant.
func normalizeTaskGrantConsumers(consumers []string) ([]string, bool) {
	if len(consumers) == 0 {
		return nil, false
	}
	normalized := make([]string, 0, len(consumers))
	seen := make(map[string]struct{}, len(consumers))
	for _, consumer := range consumers {
		trimmed := strings.TrimSpace(consumer)
		if trimmed == "" {
			return nil, false
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		normalized = append(normalized, trimmed)
	}
	return normalized, len(normalized) > 0
}
