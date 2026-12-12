package runops

import (
	"testing"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

func routeTestCall(name, arguments string) canvasruntime.Call {
	var call canvasruntime.Call
	call.ID, call.Function.Name, call.Function.Arguments = "call", name, arguments
	return call
}

func routeTestPorts(selected *string, rejected *error, admitted *bool) ToolRoutePorts {
	mark := func(name string) func() error {
		return func() error { *selected = name; return nil }
	}
	return ToolRoutePorts{
		Receipt:    func(err error) error { *selected, *rejected = "receipt", err; return nil },
		Storyboard: mark("storyboard"), WriteApproval: mark("approval"),
		PlanApproval: func(agentadapter.MutationPreview) error { *selected = "plan"; return nil },
		MediaBatch:   mark("batch"), Media: mark("media"), DirectorPreview: mark("preview"),
		Checkpoint: func(allowed bool) error { *selected, *admitted = "checkpoint", allowed; return nil },
	}
}

func TestDeniedCanvasRouteCannotReachBusinessEffects(t *testing.T) {
	for _, name := range []string{"storyboard", "generate_media", "media_batch_control", "director", "canvas"} {
		t.Run(name, func(t *testing.T) {
			selected, admitted := "", true
			var rejected error
			err := RouteTool(routeTestCall(name, `{"action":"preview","command":"rm /nodes/a"}`),
				ToolRouteScope{Allowed: false, ApprovalDecision: "approve", PermissionMode: "auto"}, routeTestPorts(&selected, &rejected, &admitted))
			if err != nil || selected != "checkpoint" || admitted || rejected != nil {
				t.Fatalf("denied route: selected=%s admitted=%v rejected=%v err=%v", selected, admitted, rejected, err)
			}
		})
	}
}

func TestReadOnlyDirectorWriteRejectsBeforeApprovalOrPreview(t *testing.T) {
	selected, admitted := "", false
	var rejected error
	err := RouteTool(routeTestCall("director", `{"action":"preview"}`),
		ToolRouteScope{Allowed: true, ReadOnly: true, PermissionMode: "auto"}, routeTestPorts(&selected, &rejected, &admitted))
	if err != nil || selected != "receipt" || rejected == nil {
		t.Fatalf("read-only write: selected=%s rejected=%v err=%v", selected, rejected, err)
	}
}

func TestMediaWithoutApprovalNeverSubmits(t *testing.T) {
	selected, admitted := "", false
	var rejected error
	err := RouteTool(routeTestCall("generate_media", `{}`), ToolRouteScope{Allowed: true, PermissionMode: "auto"}, routeTestPorts(&selected, &rejected, &admitted))
	if err != nil || selected != "approval" {
		t.Fatalf("unapproved media selected=%s err=%v", selected, err)
	}
}

func TestPlanApprovalEligibilityUsesRequestProfile(t *testing.T) {
	call := routeTestCall("plan_update", `{"items":[{"id":"a","title":"A"},{"id":"b","title":"B"}]}`)
	base := ToolRouteScope{PermissionMode: "request_approval"}
	if !FirstPlanApproval(base, call) {
		t.Fatal("first multi-step plan should request approval")
	}
	for _, scope := range []ToolRouteScope{
		{PermissionMode: "request_approval", PlanReadOnly: true},
		{PermissionMode: "request_approval", HasApproval: true},
		{PermissionMode: "request_approval", PlanItems: 1},
		{PermissionMode: "auto"},
	} {
		if FirstPlanApproval(scope, call) {
			t.Fatalf("ineligible plan requested approval: %+v", scope)
		}
	}
}
