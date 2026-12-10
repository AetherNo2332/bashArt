package runops

import (
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

// ToolRouteScope contains server-established admission facts. It does not mint
// authorization: Allowed must come from the existing run capability check.
type ToolRouteScope struct {
	Allowed, ReadOnly, HasApproval   bool
	PlanReadOnly                     bool
	PermissionMode, ApprovalDecision string
	PlanItems                        int
}

// ToolRoutePorts bind effects to the existing execution or approval transaction.
type ToolRoutePorts struct {
	Receipt         func(error) error
	Storyboard      func() error
	WriteApproval   func() error
	PlanApproval    func(agentadapter.MutationPreview) error
	MediaBatch      func() error
	Media           func() error
	DirectorPreview func() error
	Checkpoint      func(bool) error
}

func RouteTool(call canvasruntime.Call, scope ToolRouteScope, p ToolRoutePorts) error {
	if p.Receipt == nil || p.Storyboard == nil || p.WriteApproval == nil || p.PlanApproval == nil || p.Checkpoint == nil {
		return ErrUnavailable
	}
	if scope.Allowed {
		write := canvasruntime.WriteCall(call)
		if scope.ReadOnly && write {
			switch call.Function.Name {
			case "director":
				return p.Receipt(canvasruntime.Forbidden("只读模式下 director 只允许 action=read"))
			case "canvas":
				return p.Receipt(canvasruntime.CloudAgentCanvasCommandReadOnlyError(call))
			}
		}
		if call.Function.Name == "storyboard" {
			return p.Storyboard()
		}
		if needsWriteApproval(call, scope, write) {
			return p.WriteApproval()
		}
		if call.Function.Name == "plan_update" && FirstPlanApproval(scope, call) {
			preview, _ := canvasruntime.PlanApprovalPreview(call)
			return p.PlanApproval(preview)
		}
	}
	return RouteAdmittedTool(call, scope, p)
}

func needsWriteApproval(call canvasruntime.Call, scope ToolRouteScope, write bool) bool {
	if !write || scope.HasApproval {
		return false
	}
	if scope.PermissionMode == "request_approval" || call.Function.Name == "generate_media" {
		return true
	}
	return call.Function.Name == "canvas" && canvasruntime.CloudAgentCanvasCommandDestructive(call)
}

func FirstPlanApproval(scope ToolRouteScope, call canvasruntime.Call) bool {
	if scope.HasApproval || scope.PlanItems != 0 || scope.PlanReadOnly || scope.PermissionMode != "request_approval" {
		return false
	}
	_, ok := canvasruntime.PlanApprovalPreview(call)
	return ok
}

func RouteAdmittedTool(call canvasruntime.Call, scope ToolRouteScope, p ToolRoutePorts) error {
	if p.Checkpoint == nil || p.MediaBatch == nil || p.Media == nil || p.DirectorPreview == nil {
		return ErrUnavailable
	}
	if scope.Allowed {
		switch call.Function.Name {
		case "media_batch_control":
			return p.MediaBatch()
		case "generate_media":
			if scope.ApprovalDecision == "approve" {
				return p.Media()
			}
		case "director":
			if canvasruntime.WriteCall(call) && DirectorPreviewAction(call) {
				return p.DirectorPreview()
			}
		}
	}
	return p.Checkpoint(scope.Allowed)
}
