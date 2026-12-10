package mediaflow

import (
	"encoding/json"
	"yingce/backend/internal/agent/checkpointpatch"
	agenttool "yingce/backend/internal/agent/tool"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
)

// EditApproval is executed by the existing approval CAS transaction. It returns
// only compared owned changes, so the host can commit its other approval fields.
func (r *Runtime) EditApproval(tx Transaction, run Run, settings CloudAgentMediaSettings) (Commit, error) {
	if r == nil || missing(tx) {
		return Commit{}, ErrUnavailable
	}
	s, err := decodeState(run.Checkpoint)
	if err != nil {
		return Commit{}, err
	}
	if s.Approval == nil {
		return Commit{}, cpapp.CreationConflict("审批不存在或已过期")
	}
	call := s.Approval.Call
	if call.Function.Name != "generate_media" {
		return Commit{}, kernel.BadAuthRequest("当前审批不是图片生成，不能修改生成参数")
	}
	var args Args
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return Commit{}, err
	}
	pinned, err := r.approvalSelection(run, s, call, &args, settings)
	if err != nil {
		return Commit{}, err
	}
	if err := applyCloudAgentMediaApprovalSettings(&args, settings); err != nil {
		return Commit{}, err
	}
	args.Prepared = nil
	saved := s.Approval
	s.Approval = nil
	raw, err := cloudAgentMediaCallArguments(args)
	if err != nil {
		return Commit{}, err
	}
	call.Function.Arguments = string(raw)
	req, plan, err := r.prepareInternal(run, s, call, args)
	s.Approval = saved
	if err != nil {
		return Commit{}, err
	}
	if pinned != nil {
		retained := *pinned
		retained.PriceTierID = ""
		req.PinnedRoute = &retained
	}
	preparedTask, err := r.deps.Admission.Prepare(run.UserID, req)
	if err != nil {
		return Commit{}, err
	}
	if preparedTask.Task == nil {
		return Commit{}, ErrUnavailable
	}
	if err := validateResolvedEdit(&req, &plan, preparedTask.Task.InputJSON); err != nil {
		return Commit{}, err
	}
	if err := resolvedDefaults(&req, &plan, preparedTask.Task); err != nil {
		return Commit{}, err
	}
	if err := validateCloudAgentMediaArgs(plan.Args, s); err != nil {
		return Commit{}, err
	}
	document, err := tx.Documents().ReadDocument(run.UserID, run.CanvasID)
	if err != nil {
		return Commit{}, err
	}
	prepared, err := tx.PrepareApproval(run.UserID, document, plan, req, preparedTask.Task, preparedTask.Order)
	if err != nil {
		return Commit{}, err
	}
	return r.finishApprovalEdit(tx, run, s, call, plan, prepared)
}
func (r *Runtime) approvalSelection(run Run, s *mediaState, call Call, args *Args, settings CloudAgentMediaSettings) (*logicalmodel.PinnedRoute, error) {
	if cloudAgentMediaSettingsSelectModel(settings) {
		return nil, nil
	}
	restored, err := r.restoreSelection(run, s, call, args)
	if err != nil {
		return nil, err
	}
	if !restored {
		return nil, cpapp.CreationConflict("审批缺少原模型选择，请重新准备并批准")
	}
	return s.Approval.Prepared.PinnedRoute, nil
}
func (r *Runtime) finishApprovalEdit(tx Transaction, run Run, s *mediaState, call Call, plan Plan, prepared *Prepared) (Commit, error) {
	if previous := s.Approval.Prepared; previous != nil && previous.GenerationID != "" {
		prepared.GenerationID = previous.GenerationID
		prepared.Hash = creationHash(prepared)
	}
	var signatures map[string]string
	if len(prepared.ResourceSignatures) > 0 {
		if err := json.Unmarshal(prepared.ResourceSignatures, &signatures); err != nil {
			return Commit{}, err
		}
	}
	ids := make([]string, 0, len(signatures))
	for id := range signatures {
		ids = append(ids, id)
	}
	if err := tx.ReplaceLeases(run.UserID, run.RunID, s.Approval.ID, ids, prepared.Quote.ExpiresAt); err != nil {
		return Commit{}, err
	}
	raw, err := cloudAgentMediaCallArguments(plan.Args)
	if err != nil {
		return Commit{}, err
	}
	call.Function.Arguments = string(raw)
	name, err := r.modelName(plan.Args)
	if err != nil {
		return Commit{}, err
	}
	view, err := preview(plan, name)
	if err != nil {
		return Commit{}, err
	}
	if s.CallIndex < 0 || s.CallIndex >= len(s.Calls) {
		return Commit{}, kernel.BadAuthRequest("审批调用状态无效")
	}
	s.Approval.Call, s.Approval.CallHash, s.Approval.ModelName, s.Approval.Preview, s.Approval.Prepared = call, callHash(call), name, view, prepared
	commit, err := s.commit()
	if err != nil {
		return Commit{}, err
	}
	// Calls is shared: patch exactly the matching call, not the whole call list.
	change, err := callChange(run.Checkpoint, s.CallIndex, call)
	if err != nil {
		return Commit{}, err
	}
	commit.Changes = append(commit.Changes, change)
	return commit, nil
}
func validateResolvedEdit(req *TaskRequest, plan *Plan, inputJSON string) error {
	requested, err := object(req.Input)
	if err != nil {
		return err
	}
	resolved, err := object(json.RawMessage(inputJSON))
	if err != nil {
		return err
	}
	before, _ := requested["config"].(map[string]any)
	after, _ := resolved["config"].(map[string]any)
	if text(resolved["imageResolution"]) != "" && text(before["quality"]) == text(resolved["imageResolution"]) {
		delete(before, "quality")
		plan.Args.Quality = ""
	}
	return validateCloudAgentResolvedMediaOptions(before, after)
}
func (r *Runtime) prepareInternal(run Run, s *mediaState, call Call, args Args) (TaskRequest, Plan, error) {
	var err error
	args, err = r.deps.Storyboard.ResolveArguments(run, call, args)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	if args.LogicalModelID == "" && args.ChannelID == "" && args.ChannelModelID == "" {
		if _, err := r.projectDefault(run, call.Function.Arguments, &args); err != nil {
			return TaskRequest{}, Plan{}, err
		}
	}
	return r.prepareResolved(run, s, call, args)
}
func callChange(raw json.RawMessage, index int, call Call) (checkpointpatch.Change, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return checkpointpatch.Change{}, err
	}
	var calls []json.RawMessage
	if err := json.Unmarshal(fields["calls"], &calls); err != nil {
		return checkpointpatch.Change{}, err
	}
	if index < 0 || index >= len(calls) {
		return checkpointpatch.Change{}, kernel.BadAuthRequest("审批调用状态无效")
	}
	// Preserve unknown call properties; update only the function arguments.
	var current map[string]json.RawMessage
	if err := json.Unmarshal(calls[index], &current); err != nil {
		return checkpointpatch.Change{}, err
	}
	var function map[string]json.RawMessage
	if err := json.Unmarshal(current["function"], &function); err != nil {
		return checkpointpatch.Change{}, err
	}
	arguments, err := json.Marshal(call.Function.Arguments)
	if err != nil {
		return checkpointpatch.Change{}, err
	}
	function["arguments"] = arguments
	current["function"], err = json.Marshal(function)
	if err != nil {
		return checkpointpatch.Change{}, err
	}
	calls[index], err = json.Marshal(current)
	if err != nil {
		return checkpointpatch.Change{}, err
	}
	after, err := json.Marshal(calls)
	return checkpointpatch.Change{Path: []string{"calls"}, Before: fields["calls"], After: after}, err
}
