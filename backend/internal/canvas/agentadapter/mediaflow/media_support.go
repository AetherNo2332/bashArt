package mediaflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

var normalizeCapability = analytics.NormalizeCapability
var splitCloudAgentChannelModel = logicalmodel.SplitChannelModel
var modeLabel = logicalmodel.ModeLabel
var cloudAgentCanvasHash = canvasruntime.CloudAgentCanvasHash
var cloudAgentMediaContentHash = canvasruntime.CloudAgentMediaContentHash
var mediaContentHash = canvasruntime.CloudAgentMediaContentHash
var validateCloudAgentReferenceMigration = canvasruntime.ValidateCloudAgentReferenceMigration

func cloudAgentMediaTargetIssue(node map[string]any, kind string) (string, string) {
	raw, err := json.Marshal(node)
	if err != nil {
		return "target_unavailable", err.Error()
	}
	return canvasruntime.MediaTargetIssue(raw, kind)
}

var cloudAgentContainsString = contains
var cloudAgentCanvasMediaInputIDs = canvasruntime.CloudAgentCanvasMediaInputIDs
var cloudAgentCanvasTextInputIDs = canvasruntime.CloudAgentCanvasTextInputIDs
var cloudAgentCanvasComposePrompt = canvasruntime.CloudAgentCanvasComposePrompt
var cloudAgentCharacterNode = canvasruntime.CloudAgentCharacterNode
var cloudAgentResolvedMediaHash = canvasruntime.MediaResolvedHash
var cloudAgentSafeMediaTaskError = canvasruntime.CloudAgentSafeMediaTaskError
var cloudAgentSafeUserMessage = canvasruntime.CloudAgentSafeUserMessage

type cloudAgentNodeCapability = capability.Descriptor

var registry = capability.BuiltinRegistry()

func cloudAgentNodeCapabilityForGenerationMode(mode string) (capability.Descriptor, bool) {
	return registry.ResolveGenerationMode(mode)
}
func cloudAgentNodeCapabilityForNode(node map[string]any) (capability.Descriptor, bool) {
	m, _ := node["metadata"].(map[string]any)
	return registry.ResolveNode(text(node["type"]), text(m["workflowKind"]))
}
func creationObjects(value any) (map[string]map[string]any, error) {
	result := map[string]map[string]any{}
	for _, node := range objects(value) {
		id := text(node["id"])
		if id == "" || result[id] != nil {
			return nil, kernel.BadAuthRequest("画布节点 ID 无效或重复")
		}
		result[id] = node
	}
	return result, nil
}
func cloudAgentRunTerminal(status string) bool { return agentruntime.TerminalStatus(status) }
func cloudAgentMediaConnections(edges []map[string]any, a Args) ([]map[string]any, error) {
	raw, err := json.Marshal(edges)
	if err != nil {
		return nil, err
	}
	return mediaDecode[[]map[string]any](canvasruntime.MediaConnections(raw, dependencyArgs(a)), nil)
}
func dependencyArgs(a Args) canvasruntime.MediaDependencyInput {
	return canvasruntime.MediaDependencyInput{Mode: a.Mode, Prompt: a.Prompt, NodeID: a.NodeID, Intent: a.Intent, SourceNodeID: a.SourceNodeID, ReferenceNodeIDs: a.ReferenceNodeIDs, ReferenceTransientIDs: a.ReferenceTransientIDs, StoryboardNodeID: a.StoryboardNodeID, StoryboardRowID: a.StoryboardRowID, Size: a.Size, Quality: a.Quality, Duration: a.Duration, ResolvedBindings: a.ResolvedBindings}
}
func validateCloudAgentConnection(nodes []map[string]any, from, to string, edges []map[string]any) error {
	n, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	e, err := json.Marshal(edges)
	if err != nil {
		return err
	}
	return canvasruntime.ValidateConnection(n, from, to, e)
}

type transientReference struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	MIMEType   string    `json:"mimeType"`
	ResourceID string    `json:"resourceId"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

func (r *Runtime) reference(userID, projectID string, node map[string]any) (map[string]any, string, error) {
	encoded, err := json.Marshal(node)
	if err != nil {
		return nil, "", err
	}
	raw, field, err := r.deps.References.Reference(userID, projectID, encoded)
	if err != nil {
		return nil, "", err
	}
	value, err := object(raw)
	return value, field, err
}
func (r *Runtime) preparedReferences(userID string, prepared *Prepared) (map[string]any, error) {
	raw, err := r.deps.References.PreparedReferences(userID, prepared)
	if err != nil {
		return nil, err
	}
	return object(raw)
}
func (r *Runtime) admitDocument(store DocumentStore, document Document, doc map[string]any, args Args, transient json.RawMessage) (map[string]any, error) {
	var refs map[string]transientReference
	if len(transient) > 0 {
		if err := json.Unmarshal(transient, &refs); err != nil {
			return nil, err
		}
	}
	_, _, references, err := r.legacyMediaDocument(store, document, args, refs)
	return references, err
}
func (r *Runtime) versionTargetIssue(store DocumentStore, userID, canvasID string, node map[string]any, a Args) (string, string) {
	raw, err := json.Marshal(node)
	if err != nil {
		return "target_unavailable", err.Error()
	}
	return store.VersionTargetIssue(userID, canvasID, raw, a.Intent, a.Mode)
}
func (r *Runtime) restoreSelection(run Run, s *mediaState, call Call, a *Args) (bool, error) {
	var prepared *Prepared
	hash := callHash(call)
	if s.Approval != nil && s.Approval.Call.ID == call.ID && s.Approval.CallHash == hash {
		prepared = s.Approval.Prepared
	} else if s.AutoPreparedCallHash == hash && s.AutoPreparedMedia != nil && time.Now().Before(s.AutoPreparedMedia.Quote.ExpiresAt) {
		prepared = s.AutoPreparedMedia
	}
	if prepared == nil || len(prepared.Selection) == 0 {
		return false, nil
	}
	var selection struct {
		LogicalModelID string `json:"logicalModelId"`
		ChannelModelID string `json:"channelModelId"`
	}
	if err := json.Unmarshal(prepared.Selection, &selection); err != nil {
		return false, err
	}
	if (selection.LogicalModelID == "") == (selection.ChannelModelID == "") {
		return false, kernel.BadAuthRequest("审批模型选择无效，请重新准备并批准")
	}
	a.LogicalModelID, a.ChannelModelID = selection.LogicalModelID, selection.ChannelModelID
	a.ChannelID, a.ChannelModelKey = "", ""
	if a.ChannelModelID != "" {
		resolved, err := r.resolveCloudAgentSelectionRecord(run.UserID, a.ChannelModelID)
		if err != nil {
			return false, err
		}
		a.ChannelID, a.ChannelModelKey = resolved.ChannelID, resolved.ChannelModelKey
	}
	return true, nil
}
func (r *Runtime) bindSelection(userID string, a *Args) error {
	if a.LogicalModelID != "" {
		if a.ChannelModelID != "" {
			return kernel.BadAuthRequest("模型选择同时包含逻辑模型与渠道模型")
		}
		return validateCloudAgentResolvedSelection(a)
	}
	if a.ChannelModelID == "" {
		if err := validateCloudAgentResolvedSelection(a); err != nil {
			return err
		}
		catalog, err := r.catalog(userID, false)
		if err != nil {
			return err
		}
		for _, c := range catalog.Channels {
			for _, m := range c.Models {
				if c.ID == a.ChannelID && m.ModelKey == a.ChannelModelKey {
					a.ChannelModelID = m.ID
				}
			}
		}
	}
	selection, err := r.resolveCloudAgentSelectionRecord(userID, a.ChannelModelID)
	if err != nil {
		return err
	}
	a.ChannelID, a.ChannelModelKey = selection.ChannelID, selection.ChannelModelKey
	if a.SelectionID == "" {
		a.SelectionID, err = r.issueCloudAgentSelectionID(userID, selection)
	}
	return err
}
func (r *Runtime) mediaOperation(a Args, refs map[string]any) (string, error) {
	if a.Mode != "video" {
		return cloudAgentMediaOperation(a.Mode, refs), nil
	}
	if a.VideoStartFrameNodeID != "" || a.VideoEndFrameNodeID != "" {
		return "image_to_video", nil
	}
	ops, defaultOp, err := r.deps.Models.VideoOperations(a.LogicalModelID, a.ChannelID, a.ChannelModelKey)
	if err != nil {
		return "", err
	}
	op := generation.SelectVideoOperation(ops, defaultOp, lenAnySlice(refs["referenceImages"]), lenAnySlice(refs["referenceVideos"]), lenAnySlice(refs["referenceAudios"]))
	if op == "" {
		return "", cloudAgentFieldError("logicalModelId", "unsupported_value", "所选视频模型不支持当前参考素材")
	}
	return op, nil
}
func (r *Runtime) modelName(a Args) (string, error) {
	if !cloudAgentGenerationModeSupported(a.Mode) {
		return "", kernel.BadAuthRequest("生成模式当前不受 Agent 支持")
	}
	if a.LogicalModelID != "" {
		models, err := r.logicalModels("", true)
		if err != nil {
			return "", err
		}
		for _, m := range models {
			if m.ID == a.LogicalModelID && m.Available && normalizeCapability(m.Capability) == normalizeCapability(a.Mode) {
				return m.Name, nil
			}
		}
	} else {
		catalog, err := r.catalog("", true)
		if err != nil {
			return "", err
		}
		for _, c := range catalog.Channels {
			for _, m := range c.Models {
				if c.ID == a.ChannelID && m.ModelKey == a.ChannelModelKey && m.Available && normalizeCapability(m.Capability) == normalizeCapability(a.Mode) {
					return m.DisplayName, nil
				}
			}
		}
	}
	return "", kernel.BadAuthRequest("模型目录已变化，请重新读取目录并询问用户选择模型")
}
func cloudAgentMediaCallArguments(a Args) ([]byte, error) {
	raw, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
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
	return json.Marshal(fields)
}
func specHash(task *model.Task) (string, error) {
	if task == nil {
		return "", ErrUnavailable
	}
	input, err := object(json.RawMessage(task.InputJSON))
	if err != nil {
		return "", err
	}
	delete(input, "prompt")
	raw, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	clone := *task
	clone.InputJSON = string(raw)
	return cloudAgentResolvedMediaHash(&clone)
}
func admittedWriteback(err error) bool {
	var appErr *kernel.AppError
	return errors.Is(err, ErrMissing) || (errors.As(err, &appErr) && (appErr.Status == 400 || appErr.Status == 409))
}
func safeTaskError(task *model.Task) string {
	message := kernel.TruncateRunes(cloudAgentSafeMediaTaskError(task), 90)
	if !cloudAgentSafeUserMessage(message) {
		return "媒体任务未成功"
	}
	return message
}
func fieldAt(index int, name string) string { return fmt.Sprintf("items[%d].%s", index, name) }

var callHash = canvasruntime.ApprovalCallHash
