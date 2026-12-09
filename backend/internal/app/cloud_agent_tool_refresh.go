package app

import (
	"encoding/json"
	"errors"
	"slices"
	agentreceiptcontract "yingce/backend/internal/agent/receipt"
	cpapp "yingce/backend/internal/creationplatform/application"

	agentcapability "yingce/backend/internal/agent/capability"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// cloudAgentToolState borrows the staged runtime for one synchronous operation.
// Always defer writeback, including for operations which return an error. The
// request/environment conversion and durable DTO aliases belong to app's shared
// composition boundary. Do not retain this view across checkpoints or goroutines.
func cloudAgentToolState(state *cloudAgentRuntime) (*canvasruntime.ToolState, func()) {
	if state == nil {
		return nil, func() {}
	}
	view := &canvasruntime.ToolState{Request: cloudAgentToolRequest(state.Request)}
	host := &cloudAgentToolHost{state: state, view: view}
	host.refresh()
	view.Host = host
	return view, host.writeback
}

type cloudAgentToolHost struct {
	state *cloudAgentRuntime
	view  *canvasruntime.ToolState
}

var _ canvasruntime.ToolHost = (*cloudAgentToolHost)(nil)

func (host *cloudAgentToolHost) refresh() {
	state, view := host.state, host.view
	view.Canonical = state.Canonical
	view.Capabilities = nil
	if state.Capabilities != nil {
		view.Capabilities = &canvasruntime.ToolCapabilities{
			DirectoryVersion: state.Capabilities.DirectoryVersion,
			Tools:            state.Capabilities.Tools,
		}
	}
	view.ActivatedToolCategories = state.ActivatedToolCategories
	view.ActiveTaskID = state.ActiveTaskID
	view.AdvertisedToolNames = state.AdvertisedToolNames
	view.CallAdmissions = state.CallAdmissions
	view.CallIndex = state.CallIndex
	view.Calls = state.Calls
	view.DisclosureVersion = state.DisclosureVersion
	view.EnvironmentConflicts = state.EnvironmentConflicts
	view.PiToolBatchTaskID = state.PiToolBatchTaskID
	view.SelectedToolCategory = state.SelectedToolCategory
	view.ServerSnapshotHashes = state.ServerSnapshotHashes
	view.ToolReadResults = state.ToolReadResults
	view.ToolReadReplays = state.ToolReadReplays
	view.ToolRepairs = state.ToolRepairs
	view.ToolScope = state.ToolScope
	view.VisionRequestTail = state.VisionRequestTail
}

func (host *cloudAgentToolHost) writeback() {
	state, view := host.state, host.view
	state.Canonical = view.Canonical
	if view.Capabilities == nil {
		state.Capabilities = nil
	} else {
		if state.Capabilities == nil {
			state.Capabilities = &agentcapability.Snapshot{}
		}
		// Preserve the full snapshot's authorization and directory metadata.
		state.Capabilities.DirectoryVersion = view.Capabilities.DirectoryVersion
		state.Capabilities.Tools = view.Capabilities.Tools
	}
	state.ActivatedToolCategories = view.ActivatedToolCategories
	state.ActiveTaskID = view.ActiveTaskID
	state.AdvertisedToolNames = view.AdvertisedToolNames
	state.CallAdmissions = view.CallAdmissions
	state.CallIndex = view.CallIndex
	state.Calls = view.Calls
	state.DisclosureVersion = view.DisclosureVersion
	state.EnvironmentConflicts = view.EnvironmentConflicts
	state.PiToolBatchTaskID = view.PiToolBatchTaskID
	state.SelectedToolCategory = view.SelectedToolCategory
	state.ServerSnapshotHashes = view.ServerSnapshotHashes
	state.ToolReadResults = view.ToolReadResults
	state.ToolReadReplays = view.ToolReadReplays
	state.ToolRepairs = view.ToolRepairs
	state.ToolScope = view.ToolScope
	state.VisionRequestTail = view.VisionRequestTail
	if view.ClearApproval {
		state.Approval = nil
	}
}

// Synchronize both ways around every host call. Of the current host effects,
// only legacy FlushPendingImages appends canonical messages; tail mode updates
// the app-owned vision queue instead. Stage/Describe touch the pending batch and
// receipt, Event/Drop touch events and interjections, and the other methods do
// not mutate canonical. None of these effects reads or writes Approval.
// Publishing the view first and refreshing the entire canonical afterwards
// preserves image appends even when they reuse the old backing array. Approval
// stays intact through flushing and is cleared by the tool's final writeback;
// on repair exhaustion ClearApproval is already set before DropInterjections.
// tool_result advances CallIndex before FlushPendingImages for ordinary results
// and after it for image results; neither direction may reorder that boundary.
func (host *cloudAgentToolHost) beforeEffect() func() {
	host.writeback()
	return host.refresh
}

func (host *cloudAgentToolHost) Event(runID, kind string, payload json.RawMessage) {
	defer host.beforeEffect()()
	var fields map[string]any
	if err := json.Unmarshal(payload, &fields); err != nil {
		panic(err) // Runtime event payloads must already be valid JSON.
	}
	host.state.event(runID, kind, fields)
}

func (host *cloudAgentToolHost) WithReadBudget() canvasruntime.ToolReadBudget {
	defer host.beforeEffect()()
	budget := host.state.readBudget()
	return canvasruntime.ToolReadBudget{
		ReadCallsUsed: budget.ReadCallsUsed, ReadCallsLimit: budget.ReadCallsLimit,
		ReadCallsRemaining: budget.ReadCallsRemaining,
	}
}

func (host *cloudAgentToolHost) FlushPendingImages() {
	defer host.beforeEffect()()
	cloudAgentFlushPendingImages(host.state)
}

func (host *cloudAgentToolHost) StageImageInspection(inspection canvasruntime.ToolImageInspection) {
	defer host.beforeEffect()()
	var receipt, summary map[string]any
	if err := json.Unmarshal(inspection.Receipt, &receipt); err != nil {
		panic(err)
	}
	if len(inspection.Summary) > 0 {
		if err := json.Unmarshal(inspection.Summary, &summary); err != nil {
			panic(err)
		}
	}
	cloudAgentStageImageInspection(host.state, cloudAgentImageInspection{
		Receipt: receipt, Summary: summary, ImageURL: inspection.ImageURL,
		ResourceSHA: inspection.ResourceSHA, CacheKey: inspection.CacheKey,
	})
}

func (host *cloudAgentToolHost) DescribeImageBatch(updateStagedReceipt bool) canvasruntime.ToolImageBatch {
	defer host.beforeEffect()()
	receipt := map[string]any{}
	cloudAgentDescribeImageBatch(host.state, receipt)
	// Serialization separates the staged receipt from runtime's receipt. Mirror
	// the only post-stage additions into the last staged image for image captions.
	if updateStagedReceipt && len(host.state.PendingImageInspections) > 0 {
		last := host.state.PendingImageInspections[len(host.state.PendingImageInspections)-1].Receipt
		for key, value := range receipt {
			last[key] = value
		}
	}
	var batch canvasruntime.ToolImageBatch
	for _, image := range creationMaps(receipt["batchImages"]) {
		batch.Images = append(batch.Images, canvasruntime.ToolBatchImage{
			NodeID: stringValue(image["nodeId"]), Title: stringValue(image["title"]),
		})
	}
	batch.Note = stringValue(receipt["batchNote"])
	return batch
}

func (host *cloudAgentToolHost) DropInterjections(runID, reason string) bool {
	defer host.beforeEffect()()
	return cloudAgentDropInterjections(runID, reason, host.state)
}

func (host *cloudAgentToolHost) RecordDirectorRead(fields canvasruntime.ToolDirectorRead) {
	defer host.beforeEffect()()
	cloudAgentRecordDirectorRead(host.state, map[string]any{
		"sceneId": fields.SceneID, "sceneHash": fields.SceneHash, "nodeId": fields.NodeID,
	})
}

func (host *cloudAgentToolHost) RunAllowsTool(name string) bool {
	defer host.beforeEffect()()
	return cloudAgentRunAllowsTool(host.state, name)
}

func (host *cloudAgentToolHost) RunReadOnly() bool {
	defer host.beforeEffect()()
	return cloudAgentRunReadOnly(host.state)
}

// Persist before returning the loadout to Worker. Canvas undo or compaction
// after this boundary cannot retract a tool that Pi has already registered.
func (s *Service) cloudAgentRefreshToolLoadout(run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
	owner := run.LeaseOwner
	for attempt := 0; attempt < cloudAgentInterjectionAttempts; attempt++ {
		if cloudAgentRunTerminal(run.Status) {
			return run, nil
		}
		if run.LeaseOwner != owner {
			return nil, kernel.AgentLeaseLost("Agent 租约已变化，请重新读取工具快照")
		}
		state, err := cloudAgentDecode(run)
		if err != nil {
			return nil, err
		}
		names := cloudAgentNextAdvertisedToolNames(&state)
		if slices.Equal(names, state.AdvertisedToolNames) {
			return run, nil
		}
		var updated *model.CloudAgentExecution
		err = s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			if current.LeaseOwner != owner {
				return kernel.AgentLeaseLost("Agent 租约已变化，请重新读取工具快照")
			}
			state.AdvertisedToolNames = names
			if err := cloudAgentSave(current, &state); err != nil {
				return err
			}
			updated = current
			return nil
		})
		if err == nil {
			return updated, nil
		}
		if !errors.Is(err, repository.ErrCreationConflict) {
			return nil, err
		}
		run, err = s.repo.CloudAgent(run.UserID, run.ID)
		if err != nil {
			return nil, err
		}
	}
	return nil, cpapp.CreationConflict("Agent 正在更新，请重新读取工具快照")
}

func cloudAgentActivatedCategories(state *cloudAgentRuntime) []string {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentActivatedCategories(view)
}

func cloudAgentAdmissionFor(state *cloudAgentRuntime, index int) (canvasruntime.CloudAgentCallAdmission, bool) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentAdmissionFor(view, index)
}

func cloudAgentAdvertisedTool(state *cloudAgentRuntime, name string) (map[string]any, bool) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentAdvertisedTool(view, name)
}

func cloudAgentAdvertisedToolNames(req CloudAgentRequest) []string {
	return canvasruntime.CloudAgentAdvertisedToolNames(cloudAgentToolRequest(req))
}

func cloudAgentArgumentFeedback(state *cloudAgentRuntime, call cloudAgentCall, detail map[string]any) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentArgumentFeedback(view, call, detail)
}

func cloudAgentCallPermitted(state *cloudAgentRuntime, call cloudAgentCall) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentCallPermitted(view, call)
}

func cloudAgentInvalidateReadCache(state *cloudAgentRuntime) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentInvalidateReadCache(view)
}

func cloudAgentNextAdvertisedToolNames(state *cloudAgentRuntime) []string {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentNextAdvertisedToolNames(view)
}

func cloudAgentPlatformToolNames() map[string]bool {
	return canvasruntime.CloudAgentPlatformToolNames(cloudAgentToolRequest(CloudAgentRequest{}).Environment)
}

func cloudAgentPreflightBatch(state *cloudAgentRuntime, calls []cloudAgentCall) []canvasruntime.CloudAgentCallAdmission {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentPreflightBatch(view, calls)
}

func cloudAgentReadOnlyDirectorWrite(state *cloudAgentRuntime, call cloudAgentCall) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentReadOnlyDirectorWrite(view, call)
}

func cloudAgentReadResultInContext(state *cloudAgentRuntime, result json.RawMessage) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentReadResultInContext(view, result)
}

func cloudAgentReceiptForAgentWithState(state *cloudAgentRuntime, toolName string, result any, err error) any {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentReceiptForAgentWithState(view, toolName, result, err)
}

func cloudAgentRecordToolResult(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, result any, err error) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentRecordToolResult(run, view, call, result, err)
}

func cloudAgentScrubModelToolResult(state *cloudAgentRuntime, toolName string, result any) any {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentScrubModelToolResult(view, toolName, result)
}

func cloudAgentSnapshotFeedback(state *cloudAgentRuntime, call cloudAgentCall, detail map[string]any) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentSnapshotFeedback(view, call, detail)
}

func cloudAgentToolAdvertisedForRun(state *cloudAgentRuntime, name string) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentToolAdvertisedForRun(view, name)
}

func cloudAgentToolErrorClass(req CloudAgentRequest, call cloudAgentCall, err error, allowed bool) (string, bool, string) {
	return canvasruntime.CloudAgentToolErrorClass(cloudAgentToolRequest(req), call, err, allowed)
}

func cloudAgentToolInScope(state *cloudAgentRuntime, name string) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentToolInScope(view, name)
}

func cloudAgentToolParameterContracts(name string, schema map[string]any) {
	canvasruntime.CloudAgentToolParameterContracts(cloudAgentSchemaHost{}, name, schema)
}

func cloudAgentToolResult(runID string, state *cloudAgentRuntime, call cloudAgentCall, result any, err error) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentToolResult(runID, view, call, result, err)
}

func cloudAgentTrackToolRepair(runID string, state *cloudAgentRuntime, call cloudAgentCall, result any, err error, payload map[string]any) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentTrackToolRepair(runID, view, call, result, err, payload)
}

func cloudAgentUnadvertisedToolAdmission(state *cloudAgentRuntime, name string) (string, string) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentUnadvertisedToolAdmission(view, name)
}

func validateCloudAgentRuntimeEnvironmentConflicts(state *cloudAgentRuntime) error {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.ValidateCloudAgentRuntimeEnvironmentConflicts(view)
}

const cloudAgentRereadTargetMessage = canvasruntime.CloudAgentRereadTargetMessage

var cloudAgentTokenKeyName = agentreceiptcontract.TokenKeyName
var cloudAgentIsModelTokenKey = agentreceiptcontract.IsModelTokenKey
var cloudAgentScrubModelValue = agentreceiptcontract.ScrubModelValue[any]
