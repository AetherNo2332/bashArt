package runops

import (
	"encoding/json"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvascommand/plan"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
)

type DecisionRequest struct {
	ApprovalID, Decision, Reason, SettingsHash string
	HasSettings, Permitted                     bool
}
type decisionState struct {
	Approval *struct {
		ApprovalRecord
		Decision string `json:"decision,omitempty"`
		Reason   string `json:"reason,omitempty"`
	} `json:"approval"`
	Decisions map[string]string `json:"decisions"`
	Settings  map[string]string `json:"decisionSettings"`
	Prepared  map[string]string `json:"decisionPreparedHashes"`
	Plan      *plan.PlanState   `json:"canvasPlanState"`
}

// ValidateApprovalDecision returns true for an identical replay. A settings
// change is never accepted as the same decision merely because the verb matches.
func ValidateApprovalDecision(raw json.RawMessage, status string, request DecisionRequest) (bool, error) {
	var state decisionState
	if err := json.Unmarshal(raw, &state); err != nil {
		return false, err
	}
	if previous, ok := state.Decisions[request.ApprovalID]; ok {
		if previous == request.Decision && (!request.HasSettings || state.Settings[request.ApprovalID] == request.SettingsHash) {
			return true, nil
		}
		return false, cpapp.CreationConflict("该审批已有不同决定")
	}
	if status != "waiting_approval" || state.Approval == nil || state.Approval.ID != request.ApprovalID {
		return false, cpapp.CreationConflict("审批不存在或已过期")
	}
	if request.Decision == "approve" && !request.Permitted {
		return false, &kernel.AppError{Status: 409, Code: 409, Reason: kernel.ReasonAgentApprovalNotPermitted, Message: "当前执行权限不允许这次写入；请先切换权限后再批准，或拒绝本次操作"}
	}
	return false, nil
}

type DecisionCommit struct {
	Settings func() error
	Read     func() (json.RawMessage, error)
	Apply    func([]checkpointpatch.Change) error
	Status   func(string)
	Release  func(string) error
	Event    func(json.RawMessage) error
	Save     func() error
}

func ApplyApprovalDecision(request DecisionRequest, port DecisionCommit) error {
	if !port.ready() {
		return ErrUnavailable
	}
	if request.HasSettings {
		if err := port.Settings(); err != nil {
			return err
		}
	}
	raw, err := port.Read()
	if err != nil {
		return err
	}
	var state decisionState
	if err := json.Unmarshal(raw, &state); err != nil {
		return err
	}
	if state.Approval == nil || state.Decisions == nil {
		return ErrUnavailable
	}
	changes, err := decisionChanges(raw, &state, request)
	if err != nil {
		return err
	}
	if err := port.Apply(changes); err != nil {
		return err
	}
	if request.Decision == "approve" && state.Plan != nil {
		if err := RequirePlanDecisions(state.Plan); err != nil {
			return err
		}
	}
	if request.Decision == "reject" {
		port.Status("rejected")
		event, _ := json.Marshal(struct {
			ApprovalID string `json:"approvalId"`
			Decision   string `json:"decision"`
			Reason     string `json:"reason"`
			Text       string `json:"text"`
		}{request.ApprovalID, request.Decision, request.Reason, "已拒绝本次生成，草稿节点仍保留在画布中；未提交任务、未产生扣费。你可以继续编辑后重新申请。"})
		if err := port.Event(event); err != nil {
			return err
		}
		if err := port.Release(request.ApprovalID); err != nil {
			return err
		}
		return port.Save()
	}
	port.Status("running")
	event, err := decisionApprovedEvent(state)
	if err != nil {
		return err
	}
	if err := port.Event(event); err != nil {
		return err
	}
	return port.Save()
}
func (p DecisionCommit) ready() bool {
	return p.Settings != nil && p.Read != nil && p.Apply != nil && p.Status != nil && p.Release != nil && p.Event != nil && p.Save != nil
}
func decisionChanges(raw json.RawMessage, state *decisionState, request DecisionRequest) ([]checkpointpatch.Change, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	state.Decisions[request.ApprovalID] = request.Decision
	decisions, err := json.Marshal(state.Decisions)
	if err != nil {
		return nil, err
	}
	changes := []checkpointpatch.Change{{Path: []string{"decisions"}, Before: fields["decisions"], After: decisions}}
	var approval map[string]json.RawMessage
	if err := json.Unmarshal(fields["approval"], &approval); err != nil {
		return nil, err
	}
	approval["decision"], _ = json.Marshal(request.Decision)
	approval["reason"], _ = json.Marshal(request.Reason)
	next, err := json.Marshal(approval)
	if err != nil {
		return nil, err
	}
	if request.Decision == "reject" {
		next = nil
	}
	changes = append(changes, checkpointpatch.Change{Path: []string{"approval"}, Before: fields["approval"], After: next})
	if request.Decision == "reject" {
		changes = append(changes, checkpointpatch.Change{Path: []string{"mediaBatch"}, Before: fields["mediaBatch"], After: nil})
	}
	if request.HasSettings {
		if state.Settings == nil {
			state.Settings = map[string]string{}
		}
		state.Settings[request.ApprovalID] = request.SettingsHash
		after, _ := json.Marshal(state.Settings)
		changes = append(changes, checkpointpatch.Change{Path: []string{"decisionSettings"}, Before: fields["decisionSettings"], After: after})
	}
	if request.Decision == "approve" && len(state.Approval.Prepared) > 0 && string(state.Approval.Prepared) != "null" {
		var prepared struct {
			Hash string `json:"hash"`
		}
		if err := json.Unmarshal(state.Approval.Prepared, &prepared); err != nil {
			return nil, err
		}
		if state.Prepared == nil {
			state.Prepared = map[string]string{}
		}
		state.Prepared[request.ApprovalID] = prepared.Hash
		after, _ := json.Marshal(state.Prepared)
		changes = append(changes, checkpointpatch.Change{Path: []string{"decisionPreparedHashes"}, Before: fields["decisionPreparedHashes"], After: after})
	}
	return changes, nil
}
func decisionApprovedEvent(state decisionState) (json.RawMessage, error) {
	approval := state.Approval
	event := struct {
		ApprovalID   string          `json:"approvalId"`
		Decision     string          `json:"decision"`
		Arguments    json.RawMessage `json:"arguments"`
		Preview      json.RawMessage `json:"preview"`
		ModelName    string          `json:"modelName"`
		PreparedHash *string         `json:"preparedHash,omitempty"`
		GenerationID *string         `json:"generationId,omitempty"`
	}{ApprovalID: approval.ID, Decision: "approve", Arguments: json.RawMessage(approval.Call.Function.Arguments), ModelName: approval.ModelName}
	event.Preview, _ = json.Marshal(approval.Preview)
	if len(approval.Prepared) > 0 && string(approval.Prepared) != "null" {
		var prepared struct {
			Hash         string `json:"hash"`
			GenerationID string `json:"generationId"`
		}
		if err := json.Unmarshal(approval.Prepared, &prepared); err != nil {
			return nil, err
		}
		event.PreparedHash, event.GenerationID = &prepared.Hash, &prepared.GenerationID
	}
	return json.Marshal(event)
}
func RequirePlanDecisions(state *plan.PlanState) error {
	for _, entry := range state.Ops {
		if entry.Status == plan.StatusPending && entry.Decision == "" {
			return cpapp.CreationConflict("以下 op 尚未逐项决策：" + entry.ID)
		}
	}
	return nil
}
