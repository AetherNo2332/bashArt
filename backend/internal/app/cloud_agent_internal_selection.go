package app

import (
	"encoding/json"
	"time"
	cpapp "yingce/backend/internal/creationplatform/application"

	"yingce/backend/internal/model"
)

func cloudAgentStripInternalSelection(fields map[string]json.RawMessage) {
	for _, key := range []string{"logicalModelId", "channelId", "channelModelKey", "channelModelId", "snapshotHash"} {
		delete(fields, key)
	}
	if string(fields["selectionId"]) == `""` {
		delete(fields, "selectionId")
	}
	for _, key := range []string{"referenceNodeIds", "referenceTransientIds"} {
		if string(fields[key]) == "null" {
			delete(fields, key)
		}
	}
}

func cloudAgentMediaBatchCallArguments(args cloudAgentMediaBatchArgs) ([]byte, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	cloudAgentStripInternalSelection(fields)
	return json.Marshal(fields)
}

// Only durable server-owned approval state stores this type. Public tool calls
// contain selectionId; logical project defaults never become a public selector.
type cloudAgentMediaSelection struct {
	LogicalModelID string `json:"logicalModelId,omitempty"`
	ChannelModelID string `json:"channelModelId,omitempty"`
}

func (s *Service) restoreCloudAgentPreparedSelection(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, args *cloudAgentMediaArgs) (bool, error) {
	if run == nil || state == nil {
		return false, nil
	}
	var prepared *cloudAgentPreparedMedia
	hash := cloudAgentApprovalCallHash(call)
	if approval := state.Approval; approval != nil && approval.Call.ID == call.ID && approval.CallHash == hash {
		prepared = approval.Prepared
	} else if state.AutoPreparedCallHash == hash && state.AutoPreparedMedia != nil && time.Now().Before(state.AutoPreparedMedia.Quote.ExpiresAt) {
		prepared = state.AutoPreparedMedia
	}
	if prepared == nil || prepared.Selection == nil {
		return false, nil
	}
	selection := prepared.Selection
	if (selection.LogicalModelID == "") == (selection.ChannelModelID == "") {
		return false, cpapp.CreationConflict("审批模型选择无效，请重新准备并批准")
	}
	args.LogicalModelID, args.ChannelModelID = selection.LogicalModelID, selection.ChannelModelID
	args.ChannelID, args.ChannelModelKey = "", ""
	if selection.ChannelModelID != "" {
		resolved, err := s.resolveCloudAgentSelectionRecord(run.UserID, selection.ChannelModelID)
		if err != nil {
			return false, err
		}
		args.ChannelID, args.ChannelModelKey = resolved.ChannelID, resolved.ChannelModelKey
	}
	return true, nil
}

// Internal callers pass typed arguments obtained from canvas metadata or a
// server-owned batch item. No JSON flag can select this entry point.
func (s *Service) prepareCloudAgentInternalMedia(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, args cloudAgentMediaArgs) (CreateTaskRequest, *cloudAgentMediaPlan, error) {
	var err error
	args, err = s.resolveCloudAgentStoryboardArgs(run, state, call.ID, call.Function.Arguments, args)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	if args.LogicalModelID == "" && args.ChannelID == "" && args.ChannelModelID == "" {
		if _, err := s.applyCloudAgentProjectDefaultModel(run, state, call.Function.Arguments, &args); err != nil {
			return CreateTaskRequest{}, nil, err
		}
	}
	return s.prepareCloudAgentResolvedMedia(run, state, call, args)
}

func (s *Service) bindCloudAgentInternalSelection(userID string, args *cloudAgentMediaArgs) error {
	if args.LogicalModelID != "" {
		if args.ChannelModelID != "" {
			return cpapp.CreationConflict("模型选择同时包含逻辑模型与渠道模型")
		}
		return validateCloudAgentResolvedSelection(args)
	}
	if args.ChannelModelID == "" {
		if err := validateCloudAgentResolvedSelection(args); err != nil {
			return err
		}
		record, err := s.SystemChannelModel(args.ChannelID, args.ChannelModelKey)
		if err != nil {
			return err
		}
		args.ChannelModelID = record.ID
	}
	resolved, err := s.resolveCloudAgentSelectionRecord(userID, args.ChannelModelID)
	if err != nil {
		return err
	}
	args.ChannelID, args.ChannelModelKey = resolved.ChannelID, resolved.ChannelModelKey
	if args.SelectionID == "" {
		args.SelectionID, err = s.issueCloudAgentSelectionID(userID, resolved)
	}
	return err
}
