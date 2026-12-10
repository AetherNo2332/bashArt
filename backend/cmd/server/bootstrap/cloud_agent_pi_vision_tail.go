package bootstrap

import (
	"context"
	"encoding/json"
	"log"
	"maps"
	"strings"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/model"
	projectagent "yingce/backend/internal/project/agentadapter"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/repository"
)

// Groups survive process recovery. A comparison is admitted as a unit.
type cloudAgentVisionGroup struct {
	Images []cloudAgentImageInspection `json:"images,omitempty"`
	Issue  string                      `json:"issue,omitempty"`
}

type cloudAgentVisionDelivery = pi.VisionDelivery

func cloudAgentFlushPendingImages(state *cloudAgentRuntime) bool {
	if state == nil {
		return false
	}
	plan := pi.PlanVisionFlush(pi.VisionFlushFacts{Available: true, Tail: state.VisionRequestTail, Pending: len(state.PendingImageInspections), BatchID: state.PiToolBatchTaskID, QueuedBatchID: state.VisionQueuedBatchID})
	if !plan.ClearPending {
		return false
	}
	inspections := state.PendingImageInspections
	state.PendingImageInspections = nil
	if plan.Queue {
		state.VisionQueuedBatchID = plan.QueuedBatchID
		return state.queueVisionBatch(inspections)
	}
	if !plan.Legacy {
		return false
	}
	for _, batch := range planCloudAgentVisionBatches(inspections, state.VisionBatchBudget) {
		state.Canonical.Messages = append(state.Canonical.Messages, map[string]any{"role": "user", "content": cloudAgentImageContentParts(batch...)})
	}
	return true
}

func (state *cloudAgentRuntime) queueVisionBatch(inspections []cloudAgentImageInspection) bool {
	facts := make([]pi.VisionImageFacts, 0, len(inspections))
	for _, item := range inspections {
		facts = append(facts, piVisionFacts(item))
	}
	plan, changed := pi.QueueVision(facts, cloudAgentVisionComparisonTargets(state.Calls))
	for _, group := range plan {
		next := cloudAgentVisionGroup{Issue: group.Issue}
		for _, index := range group.Indices {
			next.Images = append(next.Images, inspections[index])
		}
		state.VisionQueue = append(state.VisionQueue, next)
	}
	return changed
}
func piVisionFacts(item cloudAgentImageInspection) pi.VisionImageFacts {
	return pi.VisionImageFacts{NodeID: stringField(item.Receipt, "nodeId"), SHA256: item.ResourceSHA, Purpose: stringField(item.Receipt, "purpose"), URL: item.ImageURL, Cost: cloudAgentVisionImageCost(item)}
}
func piVisionGroupFacts(group cloudAgentVisionGroup) pi.VisionGroupFacts {
	facts := pi.VisionGroupFacts{Issue: group.Issue}
	for _, item := range group.Images {
		facts.Images = append(facts.Images, piVisionFacts(item))
	}
	return facts
}
func piVisionCalls(calls []cloudAgentCall) []pi.ToolCall {
	out := make([]pi.ToolCall, 0, len(calls))
	for _, call := range calls {
		var item pi.ToolCall
		item.ID = call.ID
		item.Function.Name = call.Function.Name
		item.Function.Arguments = call.Function.Arguments
		out = append(out, item)
	}
	return out
}

func cloudAgentVisionComparisonTargets(calls []cloudAgentCall) map[string]bool {
	return pi.VisionComparisonTargets(piVisionCalls(calls))
}

func cloudAgentVisionRefresh(state *cloudAgentRuntime, refresh bool, purpose string) bool {
	return pi.VisionRefresh(refresh, state != nil && state.VisionRequestTail, purpose)
}

func cloudAgentReuseDeliveredImage(state *cloudAgentRuntime, cacheKey, nodeID, sha, signature string) bool {
	observation := ""
	if state.VisionRequestTail {
		observation = state.cloudAgentImageObservationFor(nodeID, signature)
	}
	return pi.ReuseDeliveredImage(state.ImageInspectionReads[cacheKey], state.DeliveredImageSHAs[nodeID], sha, state.VisionRequestTail, observation)
}

func (state *cloudAgentRuntime) settleVisionProjection(accepted bool) {
	consumed := pi.SettleVisionProjection(len(state.VisionQueue), state.VisionProjectedGroups, state.VisionProjectedImages, accepted, func(image pi.VisionDelivery) {
		if state.DeliveredImageSHAs == nil {
			state.DeliveredImageSHAs = map[string]string{}
		}
		state.countCanvasImageAttachment(image.NodeID)
		state.noteCanvasImageAttachment(image.NodeID, image.Signature)
		state.DeliveredImageSHAs[image.NodeID] = image.SHA256
	})
	state.VisionQueue = state.VisionQueue[consumed:]
	state.VisionProjectedGroups = 0
	state.VisionProjectedImages = nil
}

// Model-facing attachments come from server-owned tool results. Recheck the
// current node binding because a user can replace or unlink it while a run waits.
func (s *Host) piProjectVisionTail(run *model.CloudAgentExecution, state *cloudAgentRuntime, canonical *canonicalAgentRequest) ([]providerMedia, error) {
	groups := make([]pi.VisionGroupFacts, 0, len(state.VisionQueue))
	for _, group := range state.VisionQueue {
		groups = append(groups, piVisionGroupFacts(group))
	}
	var refs []providerMedia
	var nodes map[string]map[string]any
	var projectID string
	var maxBytes int64
	err := pi.ProjectVisionTail(groups, len(cloudAgentCanonicalImageKeys(canonical)), pi.VisionTailPorts{
		Legacy: func() error {
			var err error
			refs, err = s.piLegacyModelStepImageReferences(run, state, canonical)
			return err
		},
		Load: func() error {
			canvas, _, doc, err := s.repo.CanvasDocumentMap(run.UserID, state.Request.CanvasID)
			if err != nil {
				return err
			}
			nodes = cloudAgentVisionNodesFromDoc(doc)
			projectID = canvas.ProjectID
			return nil
		},
		Budget: func() (pi.VisionBudget, error) {
			budget, err := s.cloudAgentVisionBatchBudget(state.Request)
			return pi.VisionBudget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}, err
		},
		LegacyUsage: func() (int, int, error) {
			legacy, err := s.piLegacyModelStepImageReferences(run, state, canonical)
			if err != nil {
				return 0, 0, err
			}
			cost := 0
			for _, image := range legacy {
				cost += cloudAgentVisionImageCost(cloudAgentImageInspection{Receipt: map[string]any{"bytes": image.Bytes, "width": image.Width, "height": image.Height}})
			}
			return len(cloudAgentCanonicalImageKeys(canonical)), cost, nil
		},
		Limits: func() error {
			limits, err := s.cloudAgentVisionReferences(state.Request)
			if err == nil {
				maxBytes = limits.MaxImageBytes
			}
			return err
		},
		Validate: func(index int) string {
			return s.verifyPiVisionGroup(run.UserID, projectID, state.VisionQueue[index], nodes, maxBytes, state)
		},
		Apply: func(positions []pi.VisionImagePosition, notes []string, consumed int) error {
			var batch []cloudAgentImageInspection
			for _, position := range positions {
				batch = append(batch, state.VisionQueue[position.Group].Images[position.Image])
			}
			state.VisionProjectedGroups = consumed
			state.VisionProjectedImages = nil
			if len(notes) > 0 {
				canonical.Messages = appendVisionRuntimeData(canonical.Messages, "【本次图片交付】"+strings.Join(notes, "\n"))
			}
			if len(batch) > 0 {
				for index, item := range batch {
					state.VisionProjectedImages = append(state.VisionProjectedImages, cloudAgentVisionDelivery{
						NodeID: stringField(item.Receipt, "nodeId"), SHA256: item.ResourceSHA, Signature: stringField(item.Receipt, "contentSignature"),
					})
					batch[index].Receipt = maps.Clone(item.Receipt)
					delete(batch[index].Receipt, "imagePending")
					batch[index].Receipt["imageAttached"] = true
					batch[index].Receipt["note"] = "本次已附送此图。观察后可提交 nodeId、sha256 和 summary 保存摘要。"
				}
				canonical.Messages = appendVisionRuntimeData(canonical.Messages, cloudAgentImageContentParts(batch...))
			}
			return nil
		},
		Resolve: func() error {
			var err error
			refs, err = s.cloudAgentAuthorizedImageReferences(run.UserID, state.Request, canonical, nil)
			return err
		},
	})
	return refs, err
}

func cloudAgentVisionNodesFromDoc(doc map[string]any) map[string]map[string]any {
	nodes := map[string]map[string]any{}
	for _, node := range creationMaps(doc["nodes"]) {
		nodes[stringField(node, "id")] = node
	}
	return nodes
}

func appendVisionRuntimeData(messages []map[string]any, content any) []map[string]any {
	return append(messages[:len(messages):len(messages)], map[string]any{
		"role": "user", "content": content, cloudAgentContextSourceKey: "runtime",
	})
}

func (s *Host) verifyPiVisionGroup(userID, projectID string, group cloudAgentVisionGroup, nodes map[string]map[string]any, maxBytes int64, state *cloudAgentRuntime) string {
	return pi.VerifyVisionGroup(piVisionGroupFacts(group), maxBytes, cloudAgentMaxImageInspectionsPerRun, pi.VisionVerificationPorts{Count: state.cloudAgentImageInspectionCount, ValidateSize: provider.ValidateVisionImageSize, Read: func(nodeID string) (pi.VisionBinding, error) {
		raw, _, err := canvasruntime.ReadMediaReference(s.repo, userID, projectID, mediaJSON(nodes[nodeID]))
		if err != nil {
			return pi.VisionBinding{}, err
		}
		var ref struct {
			StorageKey string `json:"storageKey"`
			Bytes      int64  `json:"bytes"`
		}
		err = json.Unmarshal(raw, &ref)
		return pi.VisionBinding{StorageKey: ref.StorageKey, Bytes: ref.Bytes}, err
	}})
}

func selectPiVisionTail(groups []cloudAgentVisionGroup, budget cloudAgentVisionBatchBudget, usedImages, usedCost int, validate func(cloudAgentVisionGroup) string) ([]cloudAgentImageInspection, []string, int) {
	facts := make([]pi.VisionGroupFacts, 0, len(groups))
	for _, group := range groups {
		facts = append(facts, piVisionGroupFacts(group))
	}
	positions, notes, consumed := pi.SelectVisionTail(facts, pi.VisionBudget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}, usedImages, usedCost, func(index int) string { return validate(groups[index]) })
	var images []cloudAgentImageInspection
	for _, position := range positions {
		images = append(images, groups[position.Group].Images[position.Image])
	}
	return images, notes, consumed
}

func cloudAgentStripInternalSelection(fields map[string]json.RawMessage) error {
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	next, err := mediaflow.StripInternalSelection(raw)
	if err != nil {
		return err
	}
	clear(fields)
	return json.Unmarshal(next, &fields)
}

func cloudAgentMediaBatchCallArguments(args cloudAgentMediaBatchArgs) ([]byte, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return mediaflow.StripInternalSelection(raw)
}

type cloudAgentMediaSelection struct {
	LogicalModelID string `json:"logicalModelId,omitempty"`
	ChannelModelID string `json:"channelModelId,omitempty"`
}

func (s *Host) prepareCloudAgentInternalMedia(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, args cloudAgentMediaArgs) (CreateTaskRequest, *cloudAgentMediaPlan, error) {
	if s == nil || s.AgentMedia == nil {
		return CreateTaskRequest{}, nil, mediaflow.ErrUnavailable
	}
	snapshot, err := cloudAgentMediaOperationSnapshot(run, state)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	input, err := cloudAgentMediaDomainArgs(args)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	request, plan, err := s.AgentMedia.PrepareInternal(snapshot, call, input)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	return s.cloudAgentMediaLegacyPreparation(request, plan)
}

func (s *Host) bindCloudAgentInternalSelection(userID string, args *cloudAgentMediaArgs) error {
	if s == nil || s.AgentMedia == nil || args == nil {
		return mediaflow.ErrUnavailable
	}
	input, err := cloudAgentMediaDomainArgs(*args)
	if err != nil {
		return err
	}
	next, err := s.AgentMedia.BindSelection(userID, input)
	if err != nil {
		return err
	}
	return cloudAgentMediaAdoptDomainArgs(args, next)
}

func applyCloudAgentResolvedMediaDefaults(req *CreateTaskRequest, plan *cloudAgentMediaPlan, task *model.Task) error {
	if req == nil || plan == nil || task == nil {
		return mediaflow.ErrUnavailable
	}
	next, err := cloudAgentMediaDomainPlan(plan)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(req.Input)
	if err != nil {
		return err
	}
	request, next, err := mediaflow.ApplyResolvedDefaults(mediaflow.TaskRequest{Input: raw, Prompt: req.Prompt}, next, task)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(request.Input, &req.Input); err != nil {
		return err
	}
	req.Prompt = request.Prompt
	return cloudAgentMediaAdoptDomainArgs(&plan.Args, next.Args)
}

func (s *Host) advanceCloudAgentMediaBatchControl(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if s == nil || s.AgentMedia == nil || run == nil || state == nil {
		return mediaflow.ErrUnavailable
	}
	persisted, err := cloudAgentDecode(run)
	if err != nil {
		return err
	}
	if cloudAgentHasCall(state.Calls, call.ID) && !cloudAgentHasCall(persisted.Calls, call.ID) {
		if err := s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			fresh, decodeErr := cloudAgentDecode(current)
			if decodeErr != nil {
				return decodeErr
			}
			fresh.Calls = append([]cloudAgentCall(nil), state.Calls...)
			fresh.CallIndex = state.CallIndex
			fresh.PiToolBatchTaskID = state.PiToolBatchTaskID
			return cloudAgentSave(current, &fresh)
		}); err != nil {
			return err
		}
		run, err = s.repo.CloudAgent(run.UserID, run.ID)
		if err != nil {
			return err
		}
		persisted, err = cloudAgentDecode(run)
		if err != nil {
			return err
		}
		*state = persisted
	}
	snapshot, err := s.AgentMediaSnapshot(run)
	if err != nil {
		return err
	}
	checkpoint, err := json.Marshal(state)
	if err != nil {
		return err
	}
	snapshot.Checkpoint = checkpoint
	controlErr := s.AgentMedia.ControlBatch(snapshot, call)
	latest, readErr := s.repo.CloudAgent(run.UserID, run.ID)
	if readErr == nil {
		decoded, decodeErr := cloudAgentDecode(latest)
		if decodeErr == nil {
			*state = decoded
		} else if controlErr == nil {
			controlErr = decodeErr
		}
	} else if controlErr == nil {
		controlErr = readErr
	}
	return controlErr
}

func cloudAgentHasCall(calls []cloudAgentCall, callID string) bool {
	for _, call := range calls {
		if call.ID == callID {
			return true
		}
	}
	return false
}

func validateCloudAgentMediaBatch(state *cloudAgentRuntime) error {
	if state == nil {
		return mediaflow.ErrUnavailable
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return mediaflow.ValidateBatch(raw)
}

func (s *Host) startCloudAgentMediaBatch(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if s == nil || s.AgentMedia == nil {
		return mediaflow.ErrUnavailable
	}
	snapshot, err := s.AgentMediaSnapshot(run)
	if err != nil {
		return err
	}
	return s.AgentMedia.StartApprovedBatch(snapshot, call)
}

func (s *Host) startCloudAgentMediaBatchRunner(userID, runID string) {
	if s == nil || s.AgentMedia == nil {
		return
	}
	if err := s.AgentMedia.StartBatchRunner(userID, runID); err != nil {
		log.Printf("[Agent] media runner registration failed run=%s: %v", runID, err)
	}
}

func (s *Host) runCloudAgentMediaBatch(ctx context.Context, userID, runID string) error {
	if s == nil || s.AgentMedia == nil {
		return mediaflow.ErrUnavailable
	}
	return s.AgentMedia.RunBatch(ctx, userID, runID)
}

func (s *Host) stepCloudAgentMediaBatch(ctx context.Context, userID, runID string) (bool, error) {
	if s == nil || s.AgentMedia == nil {
		return false, mediaflow.ErrUnavailable
	}
	return s.AgentMedia.StepBatch(ctx, userID, runID)
}

func (s *Host) prepareCloudAgentBatchItems(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, args cloudAgentMediaBatchArgs, doc map[string]any) ([]cloudAgentMediaBatchPrepared, int64, int, error) {
	if s == nil || s.AgentMedia == nil {
		return nil, 0, 0, mediaflow.ErrUnavailable
	}
	snapshot, err := cloudAgentMediaOperationSnapshot(run, state)
	if err != nil {
		return nil, 0, 0, err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, 0, 0, err
	}
	items, total, seconds, err := s.AgentMedia.PrepareItems(snapshot, call, args, raw)
	if err != nil {
		return nil, 0, 0, err
	}
	result := make([]cloudAgentMediaBatchPrepared, 0, len(items))
	for _, item := range items {
		entry, err := s.cloudAgentLegacyPreparedItem(item)
		if err != nil {
			return nil, 0, 0, err
		}
		result = append(result, entry)
	}
	return result, total, seconds, nil
}
func (s *Host) prepareCloudAgentGenerateItem(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, index int, args cloudAgentMediaArgs) (cloudAgentMediaBatchPrepared, error) {
	if s == nil || s.AgentMedia == nil {
		return cloudAgentMediaBatchPrepared{}, mediaflow.ErrUnavailable
	}
	snapshot, err := cloudAgentMediaOperationSnapshot(run, state)
	if err != nil {
		return cloudAgentMediaBatchPrepared{}, err
	}
	input, err := cloudAgentMediaDomainArgs(args)
	if err != nil {
		return cloudAgentMediaBatchPrepared{}, err
	}
	item, err := s.AgentMedia.PrepareItem(snapshot, call, index, input)
	if err != nil {
		return cloudAgentMediaBatchPrepared{}, err
	}
	return s.cloudAgentLegacyPreparedItem(item)
}
func (s *Host) cloudAgentLegacyPreparedItem(item mediaflow.PreparedItem) (cloudAgentMediaBatchPrepared, error) {
	var entry cloudAgentMediaBatchPrepared
	entry.model = item.ModelName
	if err := json.Unmarshal(item.Item, &entry.item); err != nil {
		return entry, err
	}
	_, plan, err := s.cloudAgentMediaLegacyPreparation(mediaflow.TaskRequest{Input: json.RawMessage(`{}`)}, item.Plan)
	entry.plan = plan
	return entry, err
}

var cloudAgentBatchConcurrency = mediaflow.BatchConcurrency

func (character *cloudAgentCharacter) definition() map[string]any {
	return mediaDecode[map[string]any](character.domain().Definition(), nil)
}

func (character *cloudAgentCharacter) read(precise bool) (map[string]any, error) {
	raw := character.domain().Read(precise)
	var view map[string]any
	if err := json.Unmarshal(raw, &view); err != nil {
		return nil, err
	}
	if precise {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, err
		}
		var roles []string
		if err := json.Unmarshal(fields["representationRoles"], &roles); err != nil {
			return nil, err
		}
		view["representationRoles"] = roles
		var representations []map[string]any
		if err := json.Unmarshal(fields["representations"], &representations); err != nil {
			return nil, err
		}
		view["representations"] = representations
	}
	return view, nil
}

func (character *cloudAgentCharacter) prompt() string { return character.domain().Prompt() }

func (character *cloudAgentCharacter) imageRepresentation() *projectapplication.CharacterRepresentationSummary {
	value := character.domain().ImageRepresentation()
	if value == nil {
		return nil
	}
	converted := projectapplication.CharacterRepresentationSummary(*value)
	return &converted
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

func projectCharacterReadView(character *projectagent.Character, precise bool) (map[string]any, error) {
	raw := character.Read(precise)
	var view map[string]any
	if err := json.Unmarshal(raw, &view); err != nil {
		return nil, err
	}
	if precise {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, err
		}
		var roles []string
		if err := json.Unmarshal(fields["representationRoles"], &roles); err != nil {
			return nil, err
		}
		view["representationRoles"] = roles
		var representations []map[string]any
		if err := json.Unmarshal(fields["representations"], &representations); err != nil {
			return nil, err
		}
		view["representations"] = representations
	}
	return view, nil
}

// Shared checkpoint and wire conversion; rules and IO execute in their owners.

type cloudAgentCreativeAnchor = canvasruntime.CreativeAnchor
type cloudAgentReferenceAnchor = canvasruntime.ReferenceAnchor

const cloudAgentRuntimeReferenceAnchorVersion = 3

func cloudAgentCreativeAnchorForCanvas(repo *repository.Repository, userID string, canvas *model.CanvasProject, prompt string, inherited *cloudAgentCreativeAnchor) (cloudAgentCreativeAnchor, error) {
	return canvasruntime.CreativeAnchorForCanvas(repo, userID, canvas, prompt, inherited, canvasReadProjection())
}
func cloudAgentContentRead(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (any, error) {
	return canvasRuleResult(canvasruntime.ContentRead(repo, userID, canvasID, call, canvasReadProjection()))
}
func cloudAgentSearchNodes(repo *repository.Repository, userID, canvasID string, doc map[string]any, call cloudAgentCall) (any, error) {
	return canvasRuleResult(canvasruntime.SearchNodes(repo, userID, canvasID, canvasReadPortJSON(doc), call, canvasReadProjection()))
}
