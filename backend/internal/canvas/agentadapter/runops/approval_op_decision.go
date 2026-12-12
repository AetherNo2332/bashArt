package runops

import (
	"encoding/json"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvascommand/plan"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
)

type OpDecisionRequest struct {
	ID, Decision, Reason string
	Permitted            bool
}

func ValidateOpDecision(raw json.RawMessage, status string, request OpDecisionRequest) (bool, error) {
	if request.Decision != "approve" && request.Decision != "reject" {
		return false, kernel.BadAuthRequest("无效审批决定")
	}
	var state decisionState
	if err := json.Unmarshal(raw, &state); err != nil {
		return false, err
	}
	current := state.Plan
	if current == nil || status != "waiting_approval" || state.Approval == nil || state.Approval.Call.Function.Name != "canvas" || current.PlanID != state.Approval.Call.ID {
		return false, cpapp.CreationConflict("该 op 审批不存在或已过期")
	}
	if request.Decision == "approve" && !request.Permitted {
		return false, cpapp.CreationConflict("当前执行权限不允许这次写入")
	}
	if previous := current.DecisionFor(request.ID); previous != "" {
		if previous == request.Decision {
			return true, nil
		}
		return false, cpapp.CreationConflict("该 op 已有不同决定")
	}
	for _, entry := range current.Ops {
		if entry.ID == request.ID && entry.Status == plan.StatusPending {
			return false, nil
		}
	}
	return false, cpapp.CreationConflict("该 op 审批不存在或已过期")
}
func OpDecisionChanges(raw json.RawMessage, request OpDecisionRequest) ([]checkpointpatch.Change, json.RawMessage, error) {
	var state decisionState
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, nil, err
	}
	if state.Plan == nil || state.Approval == nil {
		return nil, nil, ErrUnavailable
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, nil, err
	}
	state.Plan.Decide(request.ID, request.Decision)
	for index := range state.Approval.Preview.Items {
		if state.Approval.Preview.Items[index].OpID == request.ID {
			state.Approval.Preview.Items[index].Decision = request.Decision
		}
	}
	var approval map[string]json.RawMessage
	if err := json.Unmarshal(fields["approval"], &approval); err != nil {
		return nil, nil, err
	}
	preview, err := json.Marshal(state.Approval.Preview)
	if err != nil {
		return nil, nil, err
	}
	approval["preview"] = preview
	nextApproval, err := json.Marshal(approval)
	if err != nil {
		return nil, nil, err
	}
	nextPlan, err := json.Marshal(state.Plan)
	if err != nil {
		return nil, nil, err
	}
	event, err := json.Marshal(struct {
		ApprovalID string `json:"approvalId"`
		ParentID   string `json:"parentApprovalId"`
		OpID       string `json:"opId"`
		Decision   string `json:"decision"`
		Reason     string `json:"reason"`
		Text       string `json:"text"`
	}{request.ID, state.Approval.ID, request.ID, request.Decision, request.Reason, "已逐项记录该 op 的审批决定"})
	if err != nil {
		return nil, nil, err
	}
	return []checkpointpatch.Change{
		{Path: []string{"canvasPlanState"}, Before: fields["canvasPlanState"], After: nextPlan},
		{Path: []string{"approval"}, Before: fields["approval"], After: nextApproval},
	}, event, nil
}

// OpDecisionPort applies one op decision to the caller's single checkpoint
// transaction after replay and stale-card validation.
type OpDecisionPort struct {
	Raw     json.RawMessage
	Status  string
	Request OpDecisionRequest
	Mutate  func([]checkpointpatch.Change, json.RawMessage) error
}

func ApplyOpDecision(p OpDecisionPort) error {
	if len(p.Raw) == 0 || p.Mutate == nil {
		return ErrUnavailable
	}
	replay, err := ValidateOpDecision(p.Raw, p.Status, p.Request)
	if err != nil || replay {
		return err
	}
	changes, event, err := OpDecisionChanges(p.Raw, p.Request)
	if err != nil {
		return err
	}
	return p.Mutate(changes, event)
}

func ValidateDecisionArguments(decision, reason string, count int, hasSettings bool) error {
	if count > 1 {
		return kernel.BadAuthRequest("只能提交一组生成参数")
	}
	if hasSettings && decision != "approve" {
		return kernel.BadAuthRequest("仅批准生成时可修改生成参数")
	}
	if decision != "approve" && decision != "reject" {
		return kernel.BadAuthRequest("无效审批决定")
	}
	if len(reason) > 2000 {
		return kernel.BadAuthRequest("审批理由过长")
	}
	return nil
}
