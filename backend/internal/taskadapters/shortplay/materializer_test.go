package shortplay

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/task"
)

func TestPendingMaterializerFailsClosed(t *testing.T) {
	lease := task.ExecutionLease{
		TaskID:       "task-1",
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-a"},
		WorkerID:     "worker-1",
		Target:       identity.ResourceRef{Kind: KindShortplay, ID: "shortplay-a"},
		GrantID:      "grant-1",
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
		Epoch:        1,
		ExpiresAt:    time.Now().Add(time.Hour),
	}
	var materializer Materializer = PendingMaterializer{}
	if err := materializer.MaterializeLeased(context.Background(), lease); !errors.Is(err, ErrMaterializerUnwired) {
		t.Fatalf("want ErrMaterializerUnwired, got %v", err)
	}
	if err := materializer.MaterializeLeased(nil, task.ExecutionLease{}); !errors.Is(err, ErrMaterializerUnwired) {
		t.Fatalf("want ErrMaterializerUnwired without context, got %v", err)
	}
}
