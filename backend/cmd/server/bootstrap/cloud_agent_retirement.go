package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"yingce/backend/internal/agent/checkpointpatch"
	agentcontext "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/runlife"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvas/layout"
	"yingce/backend/internal/logicalmodel"
	projectagent "yingce/backend/internal/project/agentadapter"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/provider"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const retiredSubagentReason = runlife.RetiredReason
const retiredSubagentMessage = runlife.RetiredMessage

func retiredSubagentRuntime(raw string) bool { return runlife.RetiredCheckpoint(json.RawMessage(raw)) }
func (s *Host) stopRetiredSubagentRun(run *model.CloudAgentExecution) error {
	return s.mutatePiControl(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		if !runlife.RetireStatus(current.Status) {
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
func (s *Host) SweepRetiredSubagentRuns(ctx context.Context) (int, error) {
	return runlife.SweepRetired(ctx, runlife.Retirement[*model.CloudAgentExecution]{
		Candidates: func(after string, limit int) ([]runlife.RetiredCandidate[*model.CloudAgentExecution], error) {
			rows, err := s.repo.RetiredSubagentCandidates(after, limit)
			if err != nil {
				return nil, err
			}
			result := make([]runlife.RetiredCandidate[*model.CloudAgentExecution], 0, len(rows))
			for index := range rows {
				row := &rows[index]
				result = append(result, runlife.RetiredCandidate[*model.CloudAgentExecution]{ID: row.ID, WaitKind: row.WaitKind, LegacyFamily: row.LegacyFamily, Checkpoint: json.RawMessage(row.StateJSON), Value: &row.CloudAgentExecution})
			}
			return result, nil
		}, Stop: s.stopRetiredSubagentRun, Conflict: func(err error) bool { return errors.Is(err, repository.ErrCreationConflict) },
	})
}
func retiredSubagentExecutionError(run *model.CloudAgentExecution) error {
	return runlife.RetiredExecutionError(run.WaitKind, json.RawMessage(run.StateJSON))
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

func (s *Host) prepareCloudAgentMedia(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) (CreateTaskRequest, *cloudAgentMediaPlan, error) {
	args, provided, err := mediaflow.ValidateCallArguments(call.Function.Arguments)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	if err := s.preflightCloudAgentMediaSelection(run, call, args, provided); err != nil {
		return CreateTaskRequest{}, nil, err
	}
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

// preflightCloudAgentMediaSelection keeps argument and selection failures ahead
// of run-state reads. An omitted selection may still be filled by the project
// default inside Prepare, so it is only rejected when no runtime can resolve it.
func (s *Host) preflightCloudAgentMediaSelection(run *model.CloudAgentExecution, call cloudAgentCall, args mediaflow.Args, provided bool) error {
	if !provided && s != nil && s.AgentMedia != nil {
		return nil
	}
	if s == nil || s.AgentMedia == nil {
		if err := mediaflow.ValidateSelectionInput(call.Function.Arguments, args); err != nil {
			return err
		}
		return mediaflow.ErrUnavailable
	}
	userID := ""
	if run != nil {
		userID = run.UserID
	}
	_, err := s.AgentMedia.ValidateSelection(userID, call.Function.Arguments, args, false)
	return err
}

func (s *Host) prepareCloudAgentResolvedMedia(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, a cloudAgentMediaArgs) (CreateTaskRequest, *cloudAgentMediaPlan, error) {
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

func (s *Host) cloudAgentMediaLegacyPreparation(request mediaflow.TaskRequest, plan mediaflow.Plan) (CreateTaskRequest, *cloudAgentMediaPlan, error) {
	var input map[string]any
	if err := json.Unmarshal(request.Input, &input); err != nil {
		return CreateTaskRequest{}, nil, err
	}
	next := &cloudAgentMediaPlan{CallID: plan.CallID, CurrentTitle: plan.CurrentTitle, CurrentVersion: plan.CurrentVersion, Consumers: plan.Consumers}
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

func cloudAgentVisionNumber(value any) float64 {
	switch raw := value.(type) {
	case int:
		return float64(raw)
	case int64:
		return float64(raw)
	case float64:
		return raw
	case float32:
		return float64(raw)
	default:
		return 0
	}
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

type cloudAgentInspectionProjection struct {
	inspections []cloudAgentImageInspection
	batches     [][]cloudAgentImageInspection
}

func (h *cloudAgentInspectionProjection) Count() int { return len(h.inspections) }
func (h *cloudAgentInspectionProjection) Fact(index int) mediaflow.InspectionProjectionFact {
	inspection := h.inspections[index]
	return mediaflow.InspectionProjectionFact{NodeID: stringValue(inspection.Receipt["nodeId"]), Title: stringValue(inspection.Receipt["title"]), SHA256: inspection.ResourceSHA, Stats: cloudAgentVisionStats(inspection.Receipt)}
}
func (h *cloudAgentInspectionProjection) BeginBatch() {
	h.batches = append(h.batches, []cloudAgentImageInspection{})
}
func (h *cloudAgentInspectionProjection) AppendInspection(index int) {
	last := len(h.batches) - 1
	h.batches[last] = append(h.batches[last], h.inspections[index])
}
func planCloudAgentVisionBatches(inspections []cloudAgentImageInspection, budget cloudAgentVisionBatchBudget) [][]cloudAgentImageInspection {
	host := &cloudAgentInspectionProjection{inspections: inspections, batches: make([][]cloudAgentImageInspection, 0)}
	mediaflow.ProjectInspectionBatches(host, provider.VisionBatchBudget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost})
	return host.batches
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

type cloudAgentImageNodeProjection struct{ nodes []map[string]any }

func (h cloudAgentImageNodeProjection) NodeCount() int { return len(h.nodes) }
func (h cloudAgentImageNodeProjection) NodeKind(index int) string {
	return stringValue(h.nodes[index]["type"])
}
func cloudAgentInspectedImageNodeCount(doc map[string]any) int {
	return mediaflow.CountImageNodes(cloudAgentImageNodeProjection{nodes: creationMaps(doc["nodes"])})
}

func cloudAgentImageMessageNodeID(message map[string]any) string {
	if nodes := cloudAgentImageMessageNodeIDs(message); len(nodes) > 0 {
		return nodes[0]
	}
	return ""
}

func (s *Host) cloudAgentVisionEnabled(req CloudAgentRequest) bool {
	_, err := s.cloudAgentVisionReferences(req)
	return err == nil
}

func (s *Host) prepareCloudAgentImageInspection(userID, canvasID string, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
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

// Shared checkpoint and wire conversion; rules and IO execute in their owners.
type cloudAgentCreativeAnchor = canvasruntime.CreativeAnchor
type cloudAgentReferenceAnchor = canvasruntime.ReferenceAnchor

const cloudAgentRuntimeReferenceAnchorVersion = 3

type cloudAgentVisualAnchorProjection struct{ state *cloudAgentRuntime }

func (h cloudAgentVisualAnchorProjection) Count() int {
	return len(h.state.CreativeAnchor.ReferenceAssets)
}
func (h cloudAgentVisualAnchorProjection) NodeID(index int) string {
	return h.state.CreativeAnchor.ReferenceAssets[index].NodeID
}
func (h cloudAgentVisualAnchorProjection) Signature(id string) string {
	return h.state.ImageObservationSignatures[id]
}
func (h cloudAgentVisualAnchorProjection) Observe(id, signature string) string {
	return h.state.cloudAgentImageObservationFor(id, signature)
}
func (h cloudAgentVisualAnchorProjection) Apply(index int, observation mediaflow.VisualAnchorObservation) {
	asset := &h.state.CreativeAnchor.ReferenceAssets[index]
	asset.VisualIdentity, asset.RequiresVisualInspection = observation.VisualIdentity, observation.RequiresVisualInspection
	asset.ObservationStatus, asset.VisualNote = observation.ObservationStatus, observation.VisualNote
}
func (state *cloudAgentRuntime) cloudAgentSyncVisualAnchor() {
	if state == nil {
		return
	}
	mediaflow.SyncVisualAnchor(cloudAgentVisualAnchorProjection{state: state})
}

type cloudAgentDeliveredProjection struct {
	canonical canonicalAgentRequest
	delivered map[string]bool
}

func (h cloudAgentDeliveredProjection) MessageCount() int { return len(h.canonical.Messages) }
func (h cloudAgentDeliveredProjection) PartCount(message int) int {
	parts, _ := h.canonical.Messages[message]["content"].([]any)
	return len(parts)
}
func (h cloudAgentDeliveredProjection) Part(message, index int) (string, string) {
	parts, _ := h.canonical.Messages[message]["content"].([]any)
	part, _ := parts[index].(map[string]any)
	return stringField(part, "type"), stringField(part, "text")
}
func (h cloudAgentDeliveredProjection) MarkDelivered(id string) { h.delivered[id] = true }
func deliveredImageNodeIDs(canonical canonicalAgentRequest) map[string]bool {
	host := cloudAgentDeliveredProjection{canonical: canonical, delivered: map[string]bool{}}
	mediaflow.ProjectDeliveredReceipts(host)
	return host.delivered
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

type cloudAgentBatchDescription struct {
	cloudAgentInspectionProjection
	receipt map[string]any
}

func (h *cloudAgentBatchDescription) BeginBatch(count int, note string) {
	h.receipt["batchImages"], h.receipt["batchNote"] = make([]map[string]any, 0, count), note
}
func (h *cloudAgentBatchDescription) AppendImage(image mediaflow.BatchImage) {
	h.receipt["batchImages"] = append(h.receipt["batchImages"].([]map[string]any), map[string]any{"nodeId": image.NodeID, "title": image.Title})
}
func cloudAgentDescribeImageBatch(state *cloudAgentRuntime, receipt map[string]any) {
	if state == nil || receipt == nil {
		return
	}
	host := &cloudAgentBatchDescription{cloudAgentInspectionProjection: cloudAgentInspectionProjection{inspections: state.PendingImageInspections}, receipt: receipt}
	mediaflow.DescribeInspectionBatch(host)
}

func (s *Host) issueCloudAgentSelectionID(userID string, selection cloudAgentSelection) (string, error) {
	key, err := s.SettingsEncryptionKey()
	if err != nil {
		return "", err
	}
	return logicalmodel.IssueSelectionToken(userID, selection.ChannelModelID, key)
}

func (s *Host) resolveCloudAgentSelectionID(userID, token string, runtime ...*mediaflow.Runtime) (cloudAgentSelection, error) {
	r, err := s.cloudAgentSelectionRuntime(runtime...)
	if err != nil {
		return cloudAgentSelection{}, err
	}
	selection, err := r.ResolveSelection(userID, token)
	return selection, err
}

func (s *Host) cloudAgentSelectionRuntime(runtime ...*mediaflow.Runtime) (*mediaflow.Runtime, error) {
	if s == nil {
		return nil, mediaflow.ErrUnavailable
	}
	if len(runtime) > 0 && runtime[0] != nil {
		return runtime[0], nil
	}
	if s.AgentMedia == nil {
		return nil, mediaflow.ErrUnavailable
	}
	return s.AgentMedia, nil
}

func (s *Host) ResolveAgentCanvasSplitSelection(userID, token string) (runops.SplitSelection, error) {
	runtime, err := s.cloudAgentSelectionRuntime()
	if err != nil {
		return runops.SplitSelection{}, err
	}
	selection, err := runtime.ResolveSelection(userID, token)
	if err != nil {
		return runops.SplitSelection{}, err
	}
	return runops.SplitSelection{LogicalModelID: selection.LogicalModelID, ChannelID: selection.ChannelID, ModelKey: selection.ChannelModelKey}, nil
}

func (s *Host) signCloudAgentSelection(payload string) (string, error) {
	key, err := s.SettingsEncryptionKey()
	if err != nil {
		return "", err
	}
	return logicalmodel.SignSelectionPayload(payload, key), nil
}

type cloudAgentContextFrame = agentcontext.TaskFrame

func (character *cloudAgentCharacter) domain() *projectagent.Character {
	return mediaDecode[*projectagent.Character](json.Marshal(character))
}

func cloudAgentContinuationChanges(source []cloudAgentContinuationEvent) ([]cloudAgentContinuationChange, int) {
	events := make([]canvasruntime.HandoffEvent, 0, len(source))
	for _, event := range source {
		if event.Type != "canvas_updated" {
			continue
		}
		actions := make([]canvasruntime.HandoffAction, 0)
		for _, action := range creationMaps(event.Payload["actions"]) {
			actions = append(actions, canvasruntime.HandoffAction{NodeID: stringValue(action["nodeId"]), TargetNodeID: stringValue(action["targetNodeId"]), Title: stringValue(action["title"]), TargetTitle: stringValue(action["targetTitle"])})
		}
		events = append(events, canvasruntime.HandoffEvent{Type: event.Type, Operation: stringValue(event.Payload["operation"]), Actions: actions})
	}
	changes, omitted := canvasruntime.ContinuationChanges(events)
	return changes, omitted
}

func cloudAgentCapabilityGuide() string { return canvasruntime.CapabilityGuide() }

func compileCloudAgentPolicies(req CloudAgentRequest, skills []cloudAgentSkill, canvasSummary string) (string, cloudAgentPolicySnapshot, error) {
	return compileCloudAgentPoliciesForRuntime(req, skills, canvasSummary, cloudAgentSkillRuntimeNative)
}
func compileCloudAgentPoliciesForRuntime(req CloudAgentRequest, skills []cloudAgentSkill, canvasSummary, skillMode string) (string, cloudAgentPolicySnapshot, error) {
	return canvasruntime.CompileSessionPolicies(req, cloudAgentCapabilitySetVersion, cloudAgentCapabilitySetHash(), estimateCloudAgentTokens)
}

type cloudAgentFacadeStore interface {
	Ports(scope runops.FacadeScope, owned *runops.FacadeState) (runops.FacadePorts, error)
}

type cloudAgentFacadeStoreFunc func(runops.FacadeScope, *runops.FacadeState) (runops.FacadePorts, error)

func (f cloudAgentFacadeStoreFunc) Ports(scope runops.FacadeScope, owned *runops.FacadeState) (runops.FacadePorts, error) {
	return f(scope, owned)
}

func (s *Host) canvasFacadeSession(userID string, state *cloudAgentRuntime, call cloudAgentCall, policy cloudAgentFacadePolicy, store cloudAgentFacadeStore, runIDs ...string) (*runops.CommandSession, *runops.FacadeState, json.RawMessage, error) {
	if s == nil || store == nil || state == nil {
		return nil, nil, nil, runops.ErrUnavailable
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, nil, nil, err
	}
	scope := runops.FacadeScope{UserID: userID, CanvasID: state.Request.CanvasID, RunID: state.RuntimeRunID, PermissionMode: state.Request.PermissionMode, Call: call, Step: state.Step, CallIndex: state.CallIndex, Policy: policy}
	if len(runIDs) > 0 && runIDs[0] != "" {
		scope.RunID = runIDs[0]
	}
	return runops.NewFacadeSessionFromCheckpoint(scope, raw, store.Ports)
}

func applyCanvasFacadeEffects(state *cloudAgentRuntime, before json.RawMessage, owned *runops.FacadeState) error {
	current, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return runops.ApplyFacadeEffect(before, current, owned,
		func(changes []checkpointpatch.Change) error { return cloudAgentApplyCheckpointChanges(state, changes) },
		func(event runops.FacadeEvent) error {
			state.event(event.RunID, event.Kind, canvasReadPortObject(event.Payload))
			return nil
		})
}
