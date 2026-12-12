package runops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/platform"
)

func facadeSessionTestScope() FacadeScope {
	var call canvasruntime.Call
	call.ID, call.Function.Name, call.Function.Arguments = "call-1", "canvas", `{"command":"cat ./a"}`
	return FacadeScope{UserID: "user-1", CanvasID: "canvas-1", RunID: "run-1", PermissionMode: "auto",
		Call: call, Step: 3, CallIndex: 2, Policy: platform.RuntimePolicySetting{}}
}

func TestNewFacadeSessionFromCheckpointDecodesOwnedState(t *testing.T) {
	checkpoint := json.RawMessage(`{"canvasRead":{"version":3},"serverSnapshotHashes":{"node-1":"hash"},"mediaBatch":{"id":"batch"},"request":{"canvasId":"canvas-1"}}`)
	scope := facadeSessionTestScope()
	scope.Checkpoint = json.RawMessage(`{"stale":true}`)
	var boundScope FacadeScope
	var boundState *FacadeState
	factoryCalls := 0
	session, owned, before, err := NewFacadeSessionFromCheckpoint(scope, checkpoint,
		func(candidate FacadeScope, state *FacadeState) (FacadePorts, error) {
			factoryCalls++
			boundScope, boundState = candidate, state
			return FacadePorts{Revision: func(string, string) (int64, error) { return 7, nil }}, nil
		})
	if err != nil || factoryCalls != 1 || session == nil || owned == nil {
		t.Fatalf("session=%v owned=%v calls=%d err=%v", session, owned, factoryCalls, err)
	}
	if boundState != owned || session.state != owned {
		t.Fatalf("session must own the decoded facade state: bound=%p owned=%p session=%p", boundState, owned, session.state)
	}
	if !bytes.Equal(before, checkpoint) || !bytes.Equal(boundScope.Checkpoint, checkpoint) {
		t.Fatalf("checkpoint must be authoritative: before=%s scope=%s", before, boundScope.Checkpoint)
	}
	if !bytes.Equal(owned.CanvasRead, json.RawMessage(`{"version":3}`)) ||
		owned.ServerSnapshotHashes["node-1"] != "hash" || !bytes.Equal(owned.MediaBatch, json.RawMessage(`{"id":"batch"}`)) {
		t.Fatalf("decoded facade fields: %+v", owned)
	}
	if boundScope.UserID != "user-1" || boundScope.CanvasID != "canvas-1" || boundScope.RunID != "run-1" ||
		boundScope.PermissionMode != "auto" || boundScope.Step != 3 || boundScope.CallIndex != 2 || boundScope.Call.ID != "call-1" {
		t.Fatalf("scope facts changed: %+v", boundScope)
	}
	revision, err := session.CurrentRevision(context.Background(), "user-1", "canvas-1")
	if err != nil || revision != 7 {
		t.Fatalf("bound ports not reachable: revision=%d err=%v", revision, err)
	}
}

func TestNewFacadeSessionFromCheckpointAcceptsEmptyObject(t *testing.T) {
	session, owned, before, err := NewFacadeSessionFromCheckpoint(facadeSessionTestScope(), json.RawMessage(`{}`),
		func(FacadeScope, *FacadeState) (FacadePorts, error) { return FacadePorts{}, nil })
	if err != nil || session == nil || owned == nil || string(before) != "{}" {
		t.Fatalf("session=%v owned=%v before=%s err=%v", session, owned, before, err)
	}
	if len(owned.CanvasRead) != 0 || len(owned.ServerSnapshotHashes) != 0 || len(owned.MediaBatch) != 0 || len(owned.Events) != 0 {
		t.Fatalf("empty checkpoint must decode no effects: %+v", owned)
	}
}

func TestNewFacadeSessionFromCheckpointFailsClosed(t *testing.T) {
	base := facadeSessionTestScope()
	noUser := base
	noUser.UserID = ""
	blankUser := base
	blankUser.UserID = " \t"
	noCanvas := base
	noCanvas.CanvasID = ""
	cases := []struct {
		name       string
		scope      FacadeScope
		checkpoint json.RawMessage
	}{
		{name: "nil checkpoint", scope: base},
		{name: "blank checkpoint", scope: base, checkpoint: json.RawMessage(" \n")},
		{name: "null checkpoint", scope: base, checkpoint: json.RawMessage(`null`)},
		{name: "missing user", scope: noUser, checkpoint: json.RawMessage(`{}`)},
		{name: "blank user", scope: blankUser, checkpoint: json.RawMessage(`{}`)},
		{name: "missing canvas", scope: noCanvas, checkpoint: json.RawMessage(`{}`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			session, owned, before, err := NewFacadeSessionFromCheckpoint(tc.scope, tc.checkpoint,
				func(FacadeScope, *FacadeState) (FacadePorts, error) {
					called = true
					return FacadePorts{}, nil
				})
			if !errors.Is(err, ErrUnavailable) || called || session != nil || owned != nil || before != nil {
				t.Fatalf("session=%v owned=%v before=%s calls=%v err=%v", session, owned, before, called, err)
			}
		})
	}
}

func TestNewFacadeSessionFromCheckpointPropagatesDecodeError(t *testing.T) {
	factory := func(FacadeScope, *FacadeState) (FacadePorts, error) { return FacadePorts{}, nil }
	_, _, _, err := NewFacadeSessionFromCheckpoint(facadeSessionTestScope(), json.RawMessage(`{"canvasRead":`), factory)
	var syntax *json.SyntaxError
	if !errors.As(err, &syntax) {
		t.Fatalf("invalid JSON must surface the decode error: %v", err)
	}
	_, _, _, err = NewFacadeSessionFromCheckpoint(facadeSessionTestScope(), json.RawMessage(`[]`), factory)
	var typeErr *json.UnmarshalTypeError
	if !errors.As(err, &typeErr) {
		t.Fatalf("non-object checkpoint must surface the decode error: %v", err)
	}
}

func TestNewFacadeSessionFromCheckpointRequiresFactory(t *testing.T) {
	session, owned, before, err := NewFacadeSessionFromCheckpoint(facadeSessionTestScope(), json.RawMessage(`{}`), nil)
	if !errors.Is(err, ErrUnavailable) || session != nil || owned != nil || before != nil {
		t.Fatalf("session=%v owned=%v before=%s err=%v", session, owned, before, err)
	}
}

func TestNewFacadeSessionFromCheckpointPropagatesFactoryError(t *testing.T) {
	sentinel := errors.New("ports unavailable")
	session, owned, before, err := NewFacadeSessionFromCheckpoint(facadeSessionTestScope(), json.RawMessage(`{"canvasRead":{}}`),
		func(FacadeScope, *FacadeState) (FacadePorts, error) { return FacadePorts{}, sentinel })
	if !errors.Is(err, sentinel) || session != nil || owned != nil || before != nil {
		t.Fatalf("session=%v owned=%v before=%s err=%v", session, owned, before, err)
	}
}
