package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/layout"
	"yingce/backend/internal/logicalmodel"
	projectagent "yingce/backend/internal/project/agentadapter"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/provider"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const retiredSubagentReason = "agent_subagent_retired"
const retiredSubagentMessage = "旧版子代理机制已退役，本轮已停止；请新建消息继续。"

// Inspect only the legacy envelope; historical decoding remains available even
// when a retired execution is no longer eligible to run.
func retiredSubagentRuntime(raw string) bool {
	var legacy struct {
		Subagent        json.RawMessage `json:"subagent"`
		ActiveSubagents int             `json:"activeSubagents"`
		Request         struct {
			Enabled bool `json:"subagentEnabled"`
			Write   bool `json:"subagentWriteEnabled"`
		} `json:"request"`
		Capabilities struct {
			Tools map[string]int `json:"tools"`
		} `json:"capabilities"`
	}
	if json.Unmarshal([]byte(raw), &legacy) != nil {
		return false
	}
	if legacy.Request.Enabled || legacy.Request.Write || legacy.ActiveSubagents > 0 ||
		(len(legacy.Subagent) > 0 && string(legacy.Subagent) != "null") {
		return true
	}
	for _, name := range []string{"spawn_subagent", "wait_subagents", "message_subagent", "subagent_status", "send_parent_message", "finish_subagent"} {
		if legacy.Capabilities.Tools[name] > 0 {
			return true
		}
	}
	return false
}

func (s *Service) stopRetiredSubagentRun(run *model.CloudAgentExecution) error {
	return s.mutatePiControl(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		if cloudAgentRunTerminal(current.Status) {
			return nil
		}
		current.Status = "failed"
		current.FailureMessage = retiredSubagentMessage
		current.CleanupPending = true
		current.NextRecoveryAt = nil
		current.RecoveryStatus = "exhausted"
		return appendWorkerEvent(current, "run_failed", map[string]any{"reason": retiredSubagentReason, "text": retiredSubagentMessage})
	})
}

func (s *Service) SweepRetiredSubagentRuns(ctx context.Context) (int, error) {
	count, after := 0, ""
	for {
		runs, err := s.repo.RetiredSubagentCandidates(after, 100)
		if err != nil {
			return count, err
		}
		for _, candidate := range runs {
			if err := ctx.Err(); err != nil {
				return count, err
			}
			after = candidate.ID
			if !candidate.LegacyFamily && candidate.WaitKind != "subagents" && !retiredSubagentRuntime(candidate.StateJSON) {
				continue
			}
			if err := s.stopRetiredSubagentRun(&candidate.CloudAgentExecution); err != nil {
				if errors.Is(err, repository.ErrCreationConflict) {
					continue
				}
				return count, err
			}
			count++
		}
		if len(runs) < 100 {
			return count, nil
		}
	}
}

func retiredSubagentExecutionError(run *model.CloudAgentExecution) error {
	if run.WaitKind == "subagents" || retiredSubagentRuntime(run.StateJSON) {
		return kernel.NewAppError(409, retiredSubagentMessage)
	}
	return nil
}

func cloudAgentPromptReferences(refs map[string]any) agenttool.MediaPromptReferences {
	project := func(value any) []agenttool.MediaPromptReference {
		result := []agenttool.MediaPromptReference{}
		for _, ref := range creationMaps(value) {
			result = append(result, agenttool.MediaPromptReference{
				Name:                stringValue(ref["name"]),
				StorageKey:          stringValue(ref["storageKey"]),
				CanvasReferenceKind: stringValue(ref["canvasReferenceKind"]),
			})
		}
		return result
	}
	return agenttool.MediaPromptReferences{
		Images: project(refs["referenceImages"]),
		Videos: project(refs["referenceVideos"]),
		Audios: project(refs["referenceAudios"]),
	}
}

func (s *Service) prepareCloudAgentMedia(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) (CreateTaskRequest, *cloudAgentMediaPlan, error) {
	snapshot, err := cloudAgentMediaOperationSnapshot(run, state)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	if s == nil || s.AgentMedia == nil {
		return CreateTaskRequest{}, nil, mediaflow.ErrUnavailable
	}
	request, plan, err := s.AgentMedia.Prepare(snapshot, call)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	return s.cloudAgentMediaLegacyPreparation(request, plan)
}

func (s *Service) prepareCloudAgentResolvedMedia(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, a cloudAgentMediaArgs) (CreateTaskRequest, *cloudAgentMediaPlan, error) {
	snapshot, err := cloudAgentMediaOperationSnapshot(run, state)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	if s == nil || s.AgentMedia == nil {
		return CreateTaskRequest{}, nil, mediaflow.ErrUnavailable
	}
	args, err := cloudAgentMediaDomainArgs(a)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	request, plan, err := s.AgentMedia.PrepareResolved(snapshot, call, args)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	return s.cloudAgentMediaLegacyPreparation(request, plan)
}

func cloudAgentMediaOperationSnapshot(run *model.CloudAgentExecution, state *cloudAgentRuntime) (mediaflow.Run, error) {
	if run == nil || state == nil {
		return mediaflow.Run{}, mediaflow.ErrUnavailable
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return mediaflow.Run{}, err
	}
	return mediaflow.Run{Identity: mediaflow.Identity{UserID: run.UserID, RunID: run.ID, Revision: run.Revision}, CanvasID: state.Request.CanvasID, ConversationID: run.ConversationID, Status: run.Status, Checkpoint: raw}, nil
}

func (s *Service) cloudAgentMediaLegacyPreparation(request mediaflow.TaskRequest, plan mediaflow.Plan) (CreateTaskRequest, *cloudAgentMediaPlan, error) {
	var input map[string]any
	if err := json.Unmarshal(request.Input, &input); err != nil {
		return CreateTaskRequest{}, nil, err
	}
	next := &cloudAgentMediaPlan{service: s, CallID: plan.CallID, CurrentTitle: plan.CurrentTitle, CurrentVersion: plan.CurrentVersion, Consumers: plan.Consumers}
	if err := cloudAgentMediaAdoptDomainArgs(&next.Args, plan.Args); err != nil {
		return CreateTaskRequest{}, nil, err
	}
	if len(plan.TransientReferences) > 0 {
		if err := json.Unmarshal(plan.TransientReferences, &next.TransientReferences); err != nil {
			return CreateTaskRequest{}, nil, err
		}
	}
	return CreateTaskRequest{ProjectID: request.ProjectID, Type: request.Type, Operation: request.Operation, Prompt: request.Prompt, LogicalModelID: request.LogicalModelID, Model: request.Model, Input: input}, next, nil
}

type cloudAgentMediaArgs = canvasruntime.MediaArgs[cloudAgentPreparedMedia]

type cloudAgentMediaQuote = canvasruntime.MediaQuote

type cloudAgentPreparedInput = map[string]any

type cloudAgentPreparedMedia canvasruntime.PreparedMedia[pinnedLogicalRoute, cloudAgentMediaSelection, cloudAgentPreparedInput]

const cloudAgentMediaQuoteLifetime = canvasruntime.MediaQuoteLifetime

type cloudAgentCharacter struct {
	AssetID       string
	Name          string
	VersionPolicy string
	Card          projectapplication.CharacterCardSummary
}

type cloudAgentCharacterDefinitionArgs = projectagent.DefinitionArgs

type cloudAgentCharacterCreateArgs struct {
	NodeID                string
	Name                  string
	ImageNodeID           string
	PrimaryImageNodeID    string
	TurnaroundImageNodeID string
	AudioNodeID           string
	Definition            projectagent.DefinitionArgs
	X                     *float64
	Y                     *float64
}

type cloudAgentCharacterCreatePlan struct {
	Args            cloudAgentCharacterCreateArgs
	Definition      map[string]any
	ImageResourceID string
	Representations []projectapplication.CharacterRepresentationInput
	AudioResourceID string
	VoiceName       string
	Position        layout.Position
	Preview         cloudAgentApprovalPreview
}

func mediaDependencyArgs(a cloudAgentMediaArgs) canvasruntime.MediaDependencyInput {
	b := canvasruntime.MediaArgs[struct{}]{ImageResolution: a.ImageResolution, ImageParameters: a.ImageParameters, VideoWatermark: a.VideoWatermark, VideoArkPrivateAssetUpload: a.VideoArkPrivateAssetUpload, VideoStartFrameNodeID: a.VideoStartFrameNodeID, VideoEndFrameNodeID: a.VideoEndFrameNodeID, Intent: a.Intent, StoryboardNodeID: a.StoryboardNodeID, StoryboardRowID: a.StoryboardRowID, ResolvedBindings: a.ResolvedBindings, DraftRunID: a.DraftRunID, CharacterVersions: a.CharacterVersions, CharacterLabels: a.CharacterLabels, Mode: a.Mode, Prompt: a.Prompt, SelectionID: a.SelectionID, ChannelModelID: a.ChannelModelID, LogicalModelID: a.LogicalModelID, ChannelID: a.ChannelID, ChannelModelKey: a.ChannelModelKey, Duration: a.Duration, Size: a.Size, Quality: a.Quality, VideoGenerateAudio: a.VideoGenerateAudio, SnapshotHash: a.SnapshotHash, NodeID: a.NodeID, Title: a.Title, SourceNodeID: a.SourceNodeID, ReferenceNodeIDs: a.ReferenceNodeIDs, ReferenceTransientIDs: a.ReferenceTransientIDs}
	return b
}

func (p *cloudAgentPreparedMedia) domain() *canvasruntime.PreparedMedia[pinnedLogicalRoute, cloudAgentMediaSelection, cloudAgentPreparedInput] {
	return (*canvasruntime.PreparedMedia[pinnedLogicalRoute, cloudAgentMediaSelection, cloudAgentPreparedInput])(p)
}

func (p *cloudAgentPreparedMedia) publicView() *cloudAgentPreparedMedia {
	return (*cloudAgentPreparedMedia)(p.domain().PublicView())
}

func cloudAgentApprovalOutput(approval *cloudAgentApproval) *cloudAgentApproval {
	if approval == nil {
		return nil
	}
	copy := *approval
	copy.Prepared = approval.Prepared.publicView()
	return &copy
}

func cloudAgentMediaDependencyHash(doc map[string]any, args cloudAgentMediaArgs) (string, error) {
	return canvasruntime.MediaDependencyHash(mediaJSON(doc), mediaDependencyArgs(args))
}

func scopedCloudAgentMediaDependency(repo *repository.Repository, userID, canvasID string, doc map[string]any, args cloudAgentMediaArgs) (string, error) {
	return canvasruntime.ScopedMediaDependency(repo, userID, canvasID, mediaJSON(doc), mediaDependencyArgs(args))
}

var cloudAgentResourceSignature = canvasruntime.MediaResourceSignature

var cloudAgentResolvedMediaHash = canvasruntime.MediaResolvedHash

var cloudAgentQuoteHash = canvasruntime.MediaQuoteHash

func cloudAgentPreparedReferences(repo *repository.Repository, userID string, prepared *cloudAgentPreparedMedia) (map[string]any, error) {
	raw, err := canvasruntime.PreparedMediaReferences(repo, userID, prepared.domain())
	if err != nil {
		return nil, err
	}
	var result map[string]any
	err = json.Unmarshal(raw, &result)
	return result, err
}

func prepareCloudAgentMediaApproval(repo *repository.Repository, userID string, doc map[string]any, plan *cloudAgentMediaPlan, request CreateTaskRequest, task *model.Task, order *model.BillingOrder) (*cloudAgentPreparedMedia, error) {
	prepared, err := canvasruntime.PrepareMediaApproval(repo, userID, mediaJSON(doc), mediaDependencyArgs(plan.Args), request.Input, task, order, logicalmodel.PinnedRouteFromPreparedTask(task, order), &cloudAgentMediaSelection{LogicalModelID: plan.Args.LogicalModelID, ChannelModelID: plan.Args.ChannelModelID})
	return (*cloudAgentPreparedMedia)(prepared), err
}

func pinCloudAgentPreparedMedia(repo *repository.Repository, userID, runID, approvalID string, prepared *cloudAgentPreparedMedia) error {
	return canvasruntime.PinPreparedMedia(repo, userID, runID, approvalID, prepared.domain())
}

func validateCloudAgentPreparedAdmission(repo *repository.Repository, userID string, prepared *cloudAgentPreparedMedia, task *model.Task, order *model.BillingOrder, doc map[string]any, args cloudAgentMediaArgs) error {
	return canvasruntime.ValidatePreparedMediaAdmission(repo, userID, prepared.domain(), task, order, mediaJSON(doc), mediaDependencyArgs(args), projectagent.CharacterReadHost{})
}

type cloudAgentVisionCache struct {
	Version   int            `json:"version"`
	SHA256    string         `json:"sha256"`
	Stale     bool           `json:"stale"`
	Summary   map[string]any `json:"summary"`
	UpdatedAt string         `json:"updatedAt,omitempty"`
}

type cloudAgentVisionBatchBudget struct {
	MaxImages int `json:"maxImages"`
	MaxCost   int `json:"maxCost"`
}

func cloudAgentVisionImageCost(inspection cloudAgentImageInspection) int {
	return provider.VisionImageCost(cloudAgentVisionStats(inspection.Receipt))
}

func cloudAgentVisionStats(receipt map[string]any) provider.VisionImageStats {
	bytes := int64(0)
	if raw, ok := receipt["bytes"].(int64); ok {
		bytes = raw
	} else if raw, ok := receipt["bytes"].(float64); ok {
		bytes = int64(raw)
	}
	return provider.VisionImageStats{
		Bytes:  bytes,
		Width:  cloudAgentVisionNumber(receipt["width"]),
		Height: cloudAgentVisionNumber(receipt["height"]),
	}
}

func planCloudAgentVisionBatches(inspections []cloudAgentImageInspection, budget cloudAgentVisionBatchBudget) [][]cloudAgentImageInspection {
	items := make([]provider.VisionBatchItem, 0, len(inspections))
	for _, inspection := range inspections {
		items = append(items, provider.VisionBatchItem{
			NodeID: stringValue(inspection.Receipt["nodeId"]),
			SHA256: inspection.ResourceSHA,
			Stats:  cloudAgentVisionStats(inspection.Receipt),
		})
	}
	planned := provider.PlanVisionBatches(items, provider.VisionBatchBudget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost})
	first := make(map[string]cloudAgentImageInspection, len(inspections))
	for _, inspection := range inspections {
		key := stringValue(inspection.Receipt["nodeId"]) + "\x00" + inspection.ResourceSHA
		if _, exists := first[key]; !exists {
			first[key] = inspection
		}
	}
	batches := make([][]cloudAgentImageInspection, 0, len(planned))
	for _, batch := range planned {
		converted := make([]cloudAgentImageInspection, 0, len(batch))
		for _, item := range batch {
			converted = append(converted, first[item.NodeID+"\x00"+item.SHA256])
		}
		batches = append(batches, converted)
	}
	return batches
}

const (
	cloudAgentMaxImageInspectionsPerRun     = provider.VisionMaxInspectionsPerRun
	cloudAgentImageInspectionRetryAllowance = provider.VisionInspectionRetryAllowance
	cloudAgentMinImageInspectionCallsPerRun = provider.VisionMinInspectionCallsPerRun
	cloudAgentMaxImageInspectionCallsPerRun = provider.VisionMaxInspectionCallsPerRun
)

func cloudAgentImageInspectionBudget(imageNodes int) int {
	return provider.VisionInspectionBudget(imageNodes)
}

func cloudAgentInspectedImageNodeCount(doc map[string]any) int {
	if doc == nil {
		return 0
	}
	count := 0
	for _, node := range creationMaps(doc["nodes"]) {
		if stringValue(node["type"]) == "image" {
			count++
		}
	}
	return count
}

func cloudAgentImageMessageNodeID(message map[string]any) string {
	if nodes := cloudAgentImageMessageNodeIDs(message); len(nodes) > 0 {
		return nodes[0]
	}
	return ""
}

func (s *Service) cloudAgentVisionEnabled(req CloudAgentRequest) bool {
	_, err := s.cloudAgentVisionReferences(req)
	return err == nil
}

func (s *Service) prepareCloudAgentImageInspection(userID, canvasID string, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	if s == nil || s.AgentMedia == nil || state == nil {
		return nil, mediaflow.ErrUnavailable
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	result, commit, err := s.AgentMedia.InspectImage(mediaflow.Run{Identity: mediaflow.Identity{UserID: userID}, CanvasID: canvasID, Checkpoint: raw}, call)
	if err != nil {
		return nil, err
	}
	if err := cloudAgentApplyCheckpointChanges(state, commit.Changes); err != nil {
		return nil, err
	}
	var inspection cloudAgentImageInspection
	if err := json.Unmarshal(result.Receipt, &inspection.Receipt); err != nil {
		return nil, err
	}
	if len(result.Summary) > 0 {
		if err := json.Unmarshal(result.Summary, &inspection.Summary); err != nil {
			return nil, err
		}
	}
	inspection.ImageURL, inspection.ResourceSHA, inspection.CacheKey = result.ImageURL, result.ResourceSHA, result.CacheKey
	return inspection, nil
}

func (state *cloudAgentRuntime) cloudAgentSyncVisualAnchor() {
	if state == nil {
		return
	}
	for index := range state.CreativeAnchor.ReferenceAssets {
		asset := &state.CreativeAnchor.ReferenceAssets[index]
		observation := state.cloudAgentImageObservationFor(asset.NodeID, state.ImageObservationSignatures[asset.NodeID])
		if observation == "" {
			continue
		}
		asset.VisualIdentity = "inspected"
		asset.RequiresVisualInspection = false
		asset.ObservationStatus = "observed"
		asset.VisualNote = observation
	}
}

func deliveredImageNodeIDs(canonical canonicalAgentRequest) map[string]bool {
	delivered := map[string]bool{}
	for _, message := range canonical.Messages {
		parts, ok := message["content"].([]any)
		if !ok {
			continue
		}
		pendingReceipt := ""
		for _, value := range parts {
			part, _ := value.(map[string]any)
			switch stringField(part, "type") {
			case "text":
				if nodeID := cloudAgentReceiptNodeID(stringField(part, "text")); nodeID != "" {
					pendingReceipt = nodeID
				}
			case "image_url":
				if pendingReceipt != "" {
					delivered[pendingReceipt] = true
				}
			}
		}
	}
	return delivered
}

type cloudAgentImageObservation = mediaflow.Observation

const cloudAgentObservationMaxRunes = 240

var cloudAgentObservationForNode = mediaflow.ObservationForNode

func (state *cloudAgentRuntime) markCanvasImageAttached(nodeID, signature string) {
	state.markCanvasImageInspection(nodeID, true, signature)
}

func (state *cloudAgentRuntime) cloudAgentImageInspectionCount(nodeID string) int {
	if state == nil || state.ImageInspectCounts == nil {
		return 0
	}
	return state.ImageInspectCounts[nodeID]
}

func cloudAgentDescribeImageBatch(state *cloudAgentRuntime, receipt map[string]any) {
	if state == nil || receipt == nil {
		return
	}
	batch := make([]map[string]any, 0, len(state.PendingImageInspections))
	for _, inspection := range state.PendingImageInspections {
		nodeID := stringValue(inspection.Receipt["nodeId"])
		if strings.TrimSpace(nodeID) == "" {
			continue
		}
		batch = append(batch, map[string]any{"nodeId": nodeID, "title": stringValue(inspection.Receipt["title"])})
	}
	if len(batch) == 0 {
		return
	}
	receipt["batchImages"] = batch
	receipt["batchNote"] = fmt.Sprintf(
		"本批共附上 %d 张画面（见 batchImages）。若你这次请求的张数多于 %d 张，多出来的那些没有随本请求送出，需要下一步单独查看。",
		len(batch), len(batch))
}
