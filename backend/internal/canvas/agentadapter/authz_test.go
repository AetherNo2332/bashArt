package agentadapter

import (
	"errors"
	"testing"

	"yingce/backend/internal/identity"
)

func authzSnapshot() CanvasSnapshot {
	return CanvasSnapshot{
		Ref:      CanvasRef{CanvasID: "canvas-1", OwnerID: "user-1"},
		Revision: 7,
		Nodes: []NodeRef{
			{ID: "node-1", Type: "image", Title: "首图"},
			{ID: "node-locked", Type: "text", Locked: true},
		},
	}
}

func TestAuthorizeCanvasFailsClosed(t *testing.T) {
	cases := []struct {
		name      string
		principal identity.Principal
		canvas    CanvasRef
		want      error
	}{
		{"empty principal", identity.Principal{}, CanvasRef{CanvasID: "canvas-1", OwnerID: "user-1"}, ErrUnauthorized},
		{"missing canvas", identity.Principal{ID: "user-1"}, CanvasRef{OwnerID: "user-1"}, ErrCanvasRequired},
		{"missing owner", identity.Principal{ID: "user-1"}, CanvasRef{CanvasID: "canvas-1"}, ErrCanvasForbidden},
		{"cross user", identity.Principal{ID: "user-2"}, CanvasRef{CanvasID: "canvas-1", OwnerID: "user-1"}, ErrCanvasForbidden},
		{"owner", identity.Principal{ID: "user-1"}, CanvasRef{CanvasID: "canvas-1", OwnerID: "user-1"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := AuthorizeCanvas(tc.principal, tc.canvas)
			if !errors.Is(err, tc.want) {
				t.Fatalf("AuthorizeCanvas() = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestAuthorizeNodeReadRejectsUnknownAndCrossUser(t *testing.T) {
	snapshot := authzSnapshot()
	if node, err := AuthorizeNodeRead(identity.Principal{ID: "user-1"}, snapshot, "node-1"); err != nil || node.ID != "node-1" {
		t.Fatalf("owner read = %#v, %v", node, err)
	}
	if _, err := AuthorizeNodeRead(identity.Principal{ID: "user-1"}, snapshot, "node-missing"); !errors.Is(err, ErrNodeNotFound) {
		t.Fatalf("missing node must fail closed, got %v", err)
	}
	if _, err := AuthorizeNodeRead(identity.Principal{ID: "user-2"}, snapshot, "node-1"); !errors.Is(err, ErrCanvasForbidden) {
		t.Fatalf("cross-user read must fail closed, got %v", err)
	}
	if _, err := AuthorizeNodeRead(identity.Principal{}, snapshot, "node-1"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("empty principal must fail closed, got %v", err)
	}
}

func TestAuthorizeNodeWriteChecksCanvasRevisionAndLock(t *testing.T) {
	snapshot := authzSnapshot()
	principal := identity.Principal{ID: "user-1"}
	base := NodeWriteRequest{Canvas: snapshot.Ref, NodeID: "node-1", ExpectedRevision: snapshot.Revision}

	if _, err := AuthorizeNodeWrite(principal, snapshot, base); err != nil {
		t.Fatalf("owner write rejected: %v", err)
	}
	stale := base
	stale.ExpectedRevision = snapshot.Revision - 1
	if _, err := AuthorizeNodeWrite(principal, snapshot, stale); !errors.Is(err, ErrRevisionStale) {
		t.Fatalf("stale revision must fail closed, got %v", err)
	}
	locked := base
	locked.NodeID = "node-locked"
	if _, err := AuthorizeNodeWrite(principal, snapshot, locked); !errors.Is(err, ErrNodeLocked) {
		t.Fatalf("locked node must fail closed, got %v", err)
	}
	otherCanvas := base
	otherCanvas.Canvas = CanvasRef{CanvasID: "canvas-2", OwnerID: "user-1"}
	if _, err := AuthorizeNodeWrite(principal, snapshot, otherCanvas); !errors.Is(err, ErrCanvasForbidden) {
		t.Fatalf("canvas mismatch must fail closed, got %v", err)
	}
	crossUser := base
	crossUser.Canvas = CanvasRef{CanvasID: "canvas-1", OwnerID: "user-2"}
	if _, err := AuthorizeNodeWrite(principal, snapshot, crossUser); !errors.Is(err, ErrCanvasForbidden) {
		t.Fatalf("cross-user write must fail closed, got %v", err)
	}
}
