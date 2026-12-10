package bootstrap

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

func TestCloudAgentMigrationSnapshotConflictIdentity(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"app", cloudAgentSnapshotConflictError("canvas changed")},
		{"runtime", canvasruntime.CloudAgentSnapshotConflictError("canvas changed")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wrapped := fmt.Errorf("migration boundary: %w", tc.err)
			if !errors.Is(wrapped, errCloudAgentSnapshotConflict) {
				t.Fatal("conflict did not retain the app sentinel")
			}
			if !errors.Is(wrapped, canvasruntime.ErrCloudAgentSnapshotConflict) {
				t.Fatal("conflict did not retain the runtime sentinel")
			}
			if !cloudAgentSnapshotConflict(wrapped) || !canvasruntime.CloudAgentSnapshotConflict(wrapped) {
				t.Fatal("conflict classifiers disagree across the migration boundary")
			}
			var appErr *AppError
			if !errors.As(wrapped, &appErr) || appErr.Status != 409 || appErr.Code != 409 || appErr.Message != "canvas changed" {
				t.Fatalf("conflict HTTP contract changed: %v", wrapped)
			}
		})
	}
	lookalike := errors.New("canvas snapshot conflict")
	if cloudAgentSnapshotConflict(lookalike) || canvasruntime.CloudAgentSnapshotConflict(lookalike) {
		t.Fatal("matching error text acquired snapshot-conflict identity")
	}
}

func TestCloudAgentMigrationSnapshotConflictErrorClass(t *testing.T) {
	req := CloudAgentRequest{PermissionMode: "auto", ContextScope: []string{"canvas"}}
	call := cloudAgentCall{}
	call.Function.Name = "canvas_apply_ops"
	runtimeCall := canvasruntime.Call{Function: call.Function}
	for _, conflict := range []error{
		cloudAgentSnapshotConflictError("canvas changed"),
		canvasruntime.CloudAgentSnapshotConflictError("canvas changed"),
	} {
		wrapped := fmt.Errorf("outer: %w", conflict)
		class, retryable, action := cloudAgentToolErrorClass(req, call, wrapped, true)
		if class != "state_conflict" || !retryable || action != "reread_canvas" {
			t.Fatalf("app conflict classification changed: %q/%v/%q", class, retryable, action)
		}
		class, retryable, action = canvasruntime.CloudAgentToolErrorClass(cloudAgentToolRequest(req), runtimeCall, wrapped, true)
		if class != "state_conflict" || !retryable || action != "reread_canvas" {
			t.Fatalf("runtime conflict classification changed: %q/%v/%q", class, retryable, action)
		}
	}
}

func TestCloudAgentMigrationToolRequest(t *testing.T) {
	req := CloudAgentRequest{
		ContextScope: []string{"canvas"}, MemoryMode: "review", VisionEnabled: true,
		WebSearchEnabled: true, ReadOnlyProfile: true, PermissionMode: "request_approval",
		Scope: &AgentBusinessScope{Type: "drama", ID: "drama"},
	}
	request := cloudAgentToolRequest(req)
	if request.Environment == nil || request.Environment.Schemas == nil || request.Environment.Policy == nil {
		t.Fatal("tool environment is incomplete")
	}
	if !reflect.DeepEqual(request.ContextScope, req.ContextScope) || request.MemoryMode != req.MemoryMode ||
		request.VisionEnabled != req.VisionEnabled || request.WebSearchEnabled != req.WebSearchEnabled ||
		request.ReadOnlyProfile != req.ReadOnlyProfile || request.PermissionMode != req.PermissionMode || request.BusinessScopeType != "drama" {
		t.Fatalf("tool request lost frozen request facts: %+v", request)
	}
	req.ContextScope[0] = "changed"
	if request.ContextScope[0] != "canvas" {
		t.Fatal("operation request shares mutable scope storage with the app request")
	}
	if got := cloudAgentToolRequest(CloudAgentRequest{CanvasID: "canvas"}).BusinessScopeType; got != "canvas" {
		t.Fatalf("default business scope changed: %q", got)
	}
}

func TestCloudAgentMigrationToolPolicyUsesSuppliedScope(t *testing.T) {
	request := cloudAgentToolRequest(CloudAgentRequest{PermissionMode: "auto"})
	policy := request.Environment.Policy
	if policy.Allowed(request, "canvas_get_state") {
		t.Fatal("empty scope authorized a canvas tool")
	}
	expanded := request
	expanded.ContextScope = []string{"canvas"}
	if !policy.Allowed(expanded, "canvas_get_state") {
		t.Fatal("policy ignored the classifier's supplied scope override")
	}
	call := canvasruntime.Call{}
	call.Function.Name = "canvas_get_state"
	class, retryable, action := canvasruntime.CloudAgentToolErrorClass(request, call, BadAuthRequest("denied"), false)
	if class != "invalid_model_output" || !retryable || action != "use_advertised_tools" {
		t.Fatalf("out-of-scope tool classification changed: %q/%v/%q", class, retryable, action)
	}
	readOnly := expanded
	readOnly.ReadOnlyProfile = true
	if policy.Allowed(readOnly, "generate_media") {
		t.Fatal("read-only request authorized generation")
	}
	call.Function.Name = "generate_media"
	class, retryable, action = canvasruntime.CloudAgentToolErrorClass(readOnly, call, BadAuthRequest("denied"), false)
	if class != "permission_violation" || retryable || action != "ask_user" {
		t.Fatalf("read-only tool classification changed: %q/%v/%q", class, retryable, action)
	}
}
