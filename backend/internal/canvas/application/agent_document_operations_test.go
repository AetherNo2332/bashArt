package application

import (
	"context"
	"errors"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

type agentDocumentOperationFixture struct {
	received AgentDocumentWrite
	err      error
}

func (f *agentDocumentOperationFixture) ReadDocument(context.Context, string, string) (AgentDocumentSnapshot, error) {
	return AgentDocumentSnapshot{OwnerID: "owner", CanvasID: "canvas", Revision: 8, CreatedAt: time.Unix(1, 0), Document: []byte(`{"nodes":[]}`)}, f.err
}
func (f *agentDocumentOperationFixture) SaveDocument(_ context.Context, input AgentDocumentWrite) (AgentDocumentSnapshot, error) {
	f.received = input
	return AgentDocumentSnapshot{OwnerID: "owner", CanvasID: "canvas", Title: "saved", ProjectID: "project", Revision: 9, UpdatedAt: time.Unix(2, 0), Document: []byte(`{"title":"saved"}`)}, f.err
}

func TestAgentDocumentOperationsRetainRevisionAndErrorIdentity(t *testing.T) {
	fixture := &agentDocumentOperationFixture{}
	row, _, err := ReadAgentDocument(context.Background(), fixture, "owner", "canvas")
	if err != nil || row.Revision != 8 || !row.CreatedAt.Equal(time.Unix(1, 0)) {
		t.Fatalf("read snapshot lost identity: %+v %v", row, err)
	}
	raw, err := SaveAgentDocument(context.Background(), fixture, row, []byte(`{"title":"next"}`))
	if err != nil || row.Revision != 9 || row.Title != "saved" || string(raw) != `{"title":"saved"}` {
		t.Fatalf("persisted result not synchronized: %+v %s %v", row, raw, err)
	}
	if fixture.received.ExpectedRevision != 8 || !fixture.received.ReconcileReferences {
		t.Fatalf("optimistic write contract changed: %+v", fixture.received)
	}
	cause := errors.New("transaction rollback")
	fixture.err = cause
	row = &model.CanvasProject{ID: "canvas", UserID: "owner", Title: "unchanged", Revision: 4}
	if _, err := SaveAgentDocumentHistory(context.Background(), fixture, row, []byte(`{}`), []byte(`{}`)); !errors.Is(err, cause) {
		t.Fatalf("write error identity lost: %v", err)
	}
	if row.Revision != 4 || row.Title != "unchanged" || fixture.received.ReconcileReferences {
		t.Fatalf("failed history write mutated caller: %+v", row)
	}
}

func TestAgentDocumentOperationsRejectTypedNil(t *testing.T) {
	var port *agentDocumentOperationFixture
	if _, _, err := ReadAgentDocument(context.Background(), port, "owner", "canvas"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("typed nil reader accepted: %v", err)
	}
	if _, err := SaveAgentDocument(context.Background(), port, &model.CanvasProject{}, []byte(`{}`)); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("typed nil writer accepted: %v", err)
	}
}
