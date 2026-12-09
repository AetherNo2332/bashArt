package canvasruntime

import (
	"encoding/json"
	"errors"
	"strings"

	agentcapability "yingce/backend/internal/agent/capability"
	agentread "yingce/backend/internal/agent/read"
	"yingce/backend/internal/agentmemory/document"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
	taskmod "yingce/backend/internal/task"
)

type AppError = kernel.AppError
type CapabilitySpec = generation.CapabilitySpec
type ImageCapabilityConfig = generation.ImageCapabilityConfig
type VideoCapabilityConfig = generation.VideoCapabilityConfig
type ImageSizePreset = generation.ImageSizePreset
type OptionConstraint = generation.OptionConstraint
type providerHTTPError = provider.HTTPError
type providerStatePendingError = provider.StatePendingError

var BadAuthRequest = kernel.BadAuthRequest
var Forbidden = kernel.Forbidden
var taskExecutionDiagnostic = taskmod.ExecutionDiagnostic
var errCloudAgentSnapshotConflict = errors.New("canvas snapshot conflict")

const (
	agentCapabilityDirectoryVersion  = agentcapability.DirectoryVersion
	agentMemoryEntryMaxRunes         = document.EntryMaxRunes
	agentMemoryReasonMaxRunes        = document.ReasonMaxRunes
	agentMemoryOpsMax                = document.OpsMax
	cloudAgentAskUserMaxOptions      = 6
	cloudAgentAskUserMaxFields       = 16
	cloudAgentAskUserMaxFieldOptions = 8
	cloudAgentDramaReadMaxRunes      = 12000
	cloudAgentArrangeMaxNodes        = 50
	cloudAgentArrangeMaxGroups       = 12
	cloudAgentArrangeMaxGap          = 400
	cloudAgentDirectorTool           = "director"
	cloudAgentStepTimeoutError       = "画布 Agent 单步模型调用超时"
	ReasonUpstreamDNSFailed          = kernel.ReasonUpstreamDNSFailed
)

func cloudAgentSnapshotConflict(err error) bool {
	return errors.Is(err, errCloudAgentSnapshotConflict)
}
func cloudAgentSnapshotConflictError(message string) error {
	return &AppError{Status: 409, Code: 409, Message: message, Cause: errCloudAgentSnapshotConflict}
}
func creationConflict(message string) error {
	return &AppError{Status: 409, Code: 409, Message: message}
}

func cloudAgentMediaVersionRetryable(reason string) bool {
	return reason == "media_version_loading"
}

func cloudAgentStreamStalled(task *model.Task) bool {
	if task == nil || task.Status == model.TaskStatusSucceeded {
		return false
	}
	raw := strings.ToLower(task.Error)
	return strings.Contains(raw, "upstream stalled") || strings.Contains(raw, "no response data within")
}

func recordDirectorRead(state *ToolState, fields map[string]any) {
	if state == nil {
		return
	}
	state.ServerSnapshotHashes = agentread.RecordDirectorRead(state.ServerSnapshotHashes, fields)
}

func canvasWriteTool(name string) bool {
	switch name {
	case "canvas_apply_ops", "canvas_undo", "canvas_redo", "canvas_bind_asset", "canvas_arrange_nodes", "storyboard", "canvas_edit_batch_table", "canvas_create_character":
		return true
	default:
		return false
	}
}

var cloudAgentReadOnlyToolNames = []string{
	"web_search", "canvas_get_state", "canvas_read_content", "canvas_list_assets", "shortplay_list_assets",
	"canvas_search_nodes", "canvas_read_batch_table", "canvas_list_node_types", "model_list", "task_get", "drama_read_episode",
}

func readOnlyTool(name string) bool {
	return agentread.ReadOnly(name, cloudAgentReadOnlyToolNames)
}

func cloudAgentWriteCall(call cloudAgentCall) bool {
	if call.Function.Name == "canvas" {
		return cloudAgentCanvasCommandHasWrites(call)
	}
	if call.Function.Name != cloudAgentDirectorTool && call.Function.Name != "storyboard" {
		return cloudAgentWrite(call.Function.Name)
	}
	var args struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
		return true
	}
	return args.Action != "read"
}

func cloudAgentWrite(name string) bool {
	if name == "canvas_build_board" || name == "canvas_undo" || name == "canvas_redo" || name == "canvas_bind_asset" {
		return true
	}
	return name == "canvas_apply_ops" || name == "canvas_arrange_nodes" || name == "generate_media" || name == "storyboard" || name == "canvas_edit_batch_table" || name == "canvas_create_character" || name == "shortplay_asset" || name == cloudAgentDirectorTool
}

func cloudAgentRouteLabel(channelID, channelLabel string) string {
	if label := strings.TrimSpace(channelLabel); label != "" {
		return label
	}
	if strings.HasPrefix(channelID, "CHANNEL_") {
		digits := strings.TrimPrefix(channelID, "CHANNEL_")
		if digits != "" && isASCIIDigits(digits) {
			return "线路 " + digits
		}
	}
	return "未命名线路"
}

func isASCIIDigits(value string) bool {
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func (state *ToolState) Event(runID, kind string, payload json.RawMessage) {
	state.Host.Event(runID, kind, payload)
}

func (state *ToolState) event(runID, kind string, payload map[string]any) {
	state.Event(runID, kind, toolPortJSON(payload))
}

func (state *ToolState) SnapshotHashes() map[string]string {
	return state.ServerSnapshotHashes
}
