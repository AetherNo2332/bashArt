package worker

// Task-grant issuance and rotation for the task worker.
//
// The task worker grant is deliberately separate from the agent run grant:
//   - it has its own signing key(s), never the agent internal token;
//   - it carries no owner, user, run, or epoch, only the worker identity and
//     the consumer kinds the worker may claim;
//   - it is short-lived and refreshed by the worker before it expires.
//
// Rotation is an overlap window: the current signing key issues tokens while
// previously accepted keys still verify them, so a running worker is not
// forced to drop work when the secret is replaced.

import (
	"context"
	"crypto/subtle"
	"errors"
	"strings"
	"sync"
	"time"
)

var (
	// ErrTaskGrantConfig means the signer cannot be constructed safely.
	ErrTaskGrantConfig = errors.New("invalid task worker grant configuration")
	// ErrTaskGrantContext means a claim token was requested without a usable
	// context. It fails closed instead of minting a token blindly.
	ErrTaskGrantContext = errors.New("task worker grant context is required")
)

// TaskGrantPolicy is the worker identity and claim scope carried by every
// issued token. Consumers are routing hints only and must be non-empty.
type TaskGrantPolicy struct {
	WorkerID string
	// Consumers are the task consumer kinds this worker may claim.
	Consumers []string
	// TTL is the lifetime of one issued token.
	TTL time.Duration
	// RefreshBefore is how long before expiry a token is replaced. It defaults
	// to half of TTL and must be shorter than TTL.
	RefreshBefore time.Duration
}

// TaskGrantSignerOptions wires the signer. SigningKey is the only key that
// issues tokens; AcceptedKeys are previous keys kept for the rotation overlap.
type TaskGrantSignerOptions struct {
	SigningKey   []byte
	AcceptedKeys [][]byte
	Policy       TaskGrantPolicy
	Now          func() time.Time
}

// TaskGrantSigner issues, caches, and refreshes one task-worker grant token.
// It is safe for concurrent use.
type TaskGrantSigner struct {
	signer        *TaskGrants
	verifiers     []*TaskGrants
	workerID      string
	consumers     []string
	ttl           time.Duration
	refreshBefore time.Duration
	now           func() time.Time

	mu        sync.Mutex
	token     string
	refreshAt time.Time
}

// NewTaskGrantSigner validates the key material and policy up front. A short
// key, an empty worker, an empty consumer set, a non-positive TTL, or an
// overlapping refresh window is a construction error.
func NewTaskGrantSigner(options TaskGrantSignerOptions) (*TaskGrantSigner, error) {
	if len(options.SigningKey) < 32 {
		return nil, ErrTaskGrantConfig
	}
	workerID := strings.TrimSpace(options.Policy.WorkerID)
	consumers, ok := normalizeTaskGrantConsumers(options.Policy.Consumers)
	if workerID == "" || !ok {
		return nil, ErrTaskGrantConfig
	}
	ttl := options.Policy.TTL
	if ttl <= 0 {
		return nil, ErrTaskGrantConfig
	}
	refreshBefore := options.Policy.RefreshBefore
	if refreshBefore <= 0 {
		refreshBefore = ttl / 2
	}
	if refreshBefore <= 0 || refreshBefore >= ttl {
		return nil, ErrTaskGrantConfig
	}
	signer := NewTaskGrants(options.SigningKey)
	verifiers := []*TaskGrants{signer}
	for _, key := range options.AcceptedKeys {
		if len(key) < 32 || sameKey(options.SigningKey, key) {
			return nil, ErrTaskGrantConfig
		}
		for _, accepted := range verifiers[1:] {
			if sameKey(accepted.key, key) {
				return nil, ErrTaskGrantConfig
			}
		}
		verifiers = append(verifiers, NewTaskGrants(key))
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	// Issuance timestamps must use the same clock as verification windows;
	// TaskGrants defaults to wall time, so inject the configured clock.
	for _, verifier := range verifiers {
		verifier.now = func() time.Time { return now().UTC() }
	}
	return &TaskGrantSigner{
		signer: signer, verifiers: verifiers, workerID: workerID, consumers: consumers,
		ttl: ttl, refreshBefore: refreshBefore, now: now,
	}, nil
}

// WorkerGrantToken returns a token that is valid for at least RefreshBefore.
// It reuses the cached token until the refresh window opens, then reissues.
func (s *TaskGrantSigner) WorkerGrantToken(ctx context.Context) (string, error) {
	if s == nil || s.signer == nil || s.now == nil {
		return "", ErrTaskGrantConfig
	}
	if ctx == nil {
		return "", ErrTaskGrantContext
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	if s.token != "" && !s.refreshAt.IsZero() && now.Before(s.refreshAt) {
		return s.token, nil
	}
	token, err := s.signer.Issue(s.workerID, s.consumers, s.ttl)
	if err != nil {
		return "", err
	}
	s.token, s.refreshAt = token, now.Add(s.ttl-s.refreshBefore)
	return token, nil
}

// VerifyTaskWorkerGrant checks the token against the current and accepted
// rotation keys. It returns the normalized grant only when one key verifies.
func (s *TaskGrantSigner) VerifyTaskWorkerGrant(token string, now time.Time) (TaskGrant, error) {
	if s == nil || now.IsZero() {
		return TaskGrant{}, ErrTaskGrantInvalid
	}
	for _, verifier := range s.verifiers {
		grant, err := verifier.Verify(token, now)
		if err == nil {
			return grant, nil
		}
	}
	return TaskGrant{}, ErrTaskGrantInvalid
}

// Policy returns the normalized issuance policy for composition-root logging.
func (s *TaskGrantSigner) Policy() TaskGrantPolicy {
	if s == nil {
		return TaskGrantPolicy{}
	}
	return TaskGrantPolicy{
		WorkerID: s.workerID, Consumers: append([]string(nil), s.consumers...),
		TTL: s.ttl, RefreshBefore: s.refreshBefore,
	}
}

func sameKey(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare(a, b) == 1
}
