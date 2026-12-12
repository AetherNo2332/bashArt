// Package workergrant adapts the identity-layer task-worker grant signer to the
// task control-plane authorizer contract.
//
// The task core must never import identity/worker, and the identity package
// must not import task. This adapter is the only place where the two shapes
// meet: it converts the verified identity grant into the task consumer kinds
// the control plane claims for. It adds no authority of its own.
package workergrant

import (
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/identity/worker"
	"yingce/backend/internal/task"
)

// ErrVerifierUnavailable means the signer was not wired. It fails closed.
var ErrVerifierUnavailable = errors.New("task worker grant verifier: signer is required")

// Verifier implements task.TaskWorkerAuthorizer over the identity signer.
type Verifier struct {
	signer *worker.TaskGrantSigner
}

// NewVerifier validates the signer once at composition time.
func NewVerifier(signer *worker.TaskGrantSigner) (*Verifier, error) {
	if signer == nil {
		return nil, ErrVerifierUnavailable
	}
	return &Verifier{signer: signer}, nil
}

// VerifyTaskWorkerGrant converts a verified identity grant into the task
// control-plane shape. Any verification error fails closed; it is never
// downgraded to an empty grant.
func (v *Verifier) VerifyTaskWorkerGrant(token string, now time.Time) (task.WorkerGrant, error) {
	if v == nil || v.signer == nil {
		return task.WorkerGrant{}, task.ErrWorkerGrantRequired
	}
	grant, err := v.signer.VerifyTaskWorkerGrant(token, now)
	if err != nil {
		return task.WorkerGrant{}, err
	}
	workerID := strings.TrimSpace(grant.WorkerID)
	if workerID == "" || len(grant.Consumers) == 0 {
		return task.WorkerGrant{}, task.ErrWorkerGrantRequired
	}
	consumers := make([]task.ConsumerKind, 0, len(grant.Consumers))
	for _, consumer := range grant.Consumers {
		trimmed := strings.TrimSpace(consumer)
		if trimmed == "" {
			return task.WorkerGrant{}, task.ErrWorkerGrantRequired
		}
		consumers = append(consumers, task.ConsumerKind(trimmed))
	}
	return task.WorkerGrant{WorkerID: workerID, Consumers: consumers}, nil
}

var _ task.TaskWorkerAuthorizer = (*Verifier)(nil)
