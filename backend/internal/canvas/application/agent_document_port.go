package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

var ErrDocumentConflict = errors.New("canvas document changed")

// AgentDocumentSnapshot is the persisted identity and revision, never a client owner claim.
type AgentDocumentSnapshot struct {
	OwnerID, CanvasID, Title, ProjectID string
	Revision                            int64
	CreatedAt, UpdatedAt                time.Time
	Document                            json.RawMessage
}

// AgentDocumentWrite preserves the caller's optimistic revision and before document.
// ReconcileReferences selects the Agent save rules, including owned ready resources.
type AgentDocumentWrite struct {
	OwnerID, CanvasID   string
	ExpectedRevision    int64
	Before, Desired     json.RawMessage
	ReconcileReferences bool
}

// AgentDocumentPort is bound by the host to the caller's exact transaction.
type AgentDocumentPort interface {
	ReadDocument(context.Context, string, string) (AgentDocumentSnapshot, error)
	SaveDocument(context.Context, AgentDocumentWrite) (AgentDocumentSnapshot, error)
}

type AgentDocumentApplication struct{ port AgentDocumentPort }

func NewAgentDocumentApplication(port AgentDocumentPort) (*AgentDocumentApplication, error) {
	if missing(port) {
		return nil, ErrUnavailable
	}
	return &AgentDocumentApplication{port: port}, nil
}

func (a *AgentDocumentApplication) SaveLegacyCanvasDocument(userID, id string, before, after json.RawMessage) error {
	if a == nil || missing(a.port) {
		return ErrUnavailable
	}
	ctx := context.Background()
	row, err := a.port.ReadDocument(ctx, userID, id)
	if err != nil {
		return err
	}
	_, err = a.port.SaveDocument(ctx, AgentDocumentWrite{
		OwnerID: row.OwnerID, CanvasID: row.CanvasID, ExpectedRevision: row.Revision,
		Before: before, Desired: after,
	})
	return err
}
