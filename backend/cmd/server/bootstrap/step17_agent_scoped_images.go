package bootstrap

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/agent/vision"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/repository"
)

// Character resolution and readiness checks stay in the existing owners;
// canvasruntime only supplies the current store and projects the resulting key.
func step17AgentCharacterImageKey(tx *repository.Repository, userID, projectID string, raw json.RawMessage) (string, error) {
	return canvasruntime.CharacterImageKey(tx, userID, projectID, raw, step17MediaCharacterHost{})
}

func newStep17AgentImages(repo *repository.Repository, character func(*repository.Repository, string, string, json.RawMessage) (string, error)) (*vision.ScopedRuntime, error) {
	return canvasruntime.ScopedImages(repo, character)
}

func cloudAgentCanonicalImageKeys(canonical *canonicalAgentRequest) []string {
	if canonical == nil {
		return nil
	}
	raw, err := json.Marshal(canonical)
	if err != nil {
		return nil
	}
	return pi.CanonicalImageKeys(raw)
}
func (s *Host) cloudAgentImageReferences(userID string, req CloudAgentRequest, canonical *canonicalAgentRequest, isolated ...bool) ([]providerMedia, error) {
	var authorized map[string]bool
	if len(isolated) > 0 && isolated[0] && len(cloudAgentCanonicalImageKeys(canonical)) > 0 {
		var err error
		authorized, err = s.agentScopedImageKeys(userID, agentBusinessScope(req))
		if err != nil {
			return nil, err
		}
	}
	return s.cloudAgentAuthorizedImageReferences(userID, req, canonical, authorized)
}
func (s *Host) cloudAgentAuthorizedImageReferences(userID string, req CloudAgentRequest, canonical *canonicalAgentRequest, authorized map[string]bool) ([]providerMedia, error) {
	keys := cloudAgentCanonicalImageKeys(canonical)
	if len(keys) == 0 {
		return nil, nil
	}
	limits, err := s.cloudAgentVisionReferences(req)
	if err != nil {
		return nil, err
	}
	return s.AgentImageRuntime.References(userID, keys, authorized, vision.ImageLimits{MaxImages: limits.MaxImages, MaxImageBytes: limits.MaxImageBytes})
}
func (s *Host) agentScopedImageKeys(userID string, scope AgentBusinessScope) (map[string]bool, error) {
	return s.AgentImageRuntime.Keys(userID, scope.Type, scope.ID)
}

func (s *Host) piModelStepImageReferences(run *model.CloudAgentExecution, state *cloudAgentRuntime, canonical *canonicalAgentRequest) ([]providerMedia, error) {
	if state.VisionRequestTail {
		return s.piProjectVisionTail(run, state, canonical)
	}
	return s.piLegacyModelStepImageReferences(run, state, canonical)
}

func (s *Host) piLegacyModelStepImageReferences(run *model.CloudAgentExecution, state *cloudAgentRuntime, canonical *canonicalAgentRequest) ([]providerMedia, error) {
	keys := cloudAgentCanonicalImageKeys(canonical)
	var authorized map[string]bool
	var refs []providerMedia
	scope := agentBusinessScope(state.Request)
	err := pi.ProjectLegacyVision(pi.VisionLegacyFacts{ImageCount: len(keys), Scoped: state.Context != nil, CanRedact: scope.Type == "canvas" && run.ParentID != "", Budget: pi.VisionBudget{MaxImages: state.VisionBatchBudget.MaxImages, MaxCost: state.VisionBatchBudget.MaxCost}}, pi.VisionLegacyPorts{
		Authorize: func() error { var err error; authorized, err = s.agentScopedImageKeys(run.UserID, scope); return err },
		RedactHistorical: func() error {
			if !piHasUnboundImage(keys, authorized) {
				return nil
			}
			historical, err := s.piHistoricalCanvasImages(run)
			if err != nil {
				return err
			}
			*canonical, err = projectUnboundPiHistoricalImages(*canonical, historical, authorized)
			return err
		},
		Budget: func() (pi.VisionBudget, error) {
			budget, err := s.cloudAgentVisionBatchBudget(state.Request)
			return pi.VisionBudget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}, err
		},
		Project: func(budget pi.VisionBudget) {
			*canonical, _ = projectCloudAgentVisionRequest(*canonical, cloudAgentVisionBatchBudget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}, state.DeliveredImageSHAs, state.DeliveredImageComparisons)
		},
		Resolve: func() error {
			var err error
			refs, err = s.cloudAgentAuthorizedImageReferences(run.UserID, state.Request, canonical, authorized)
			return err
		},
	})
	return refs, err
}

func piHasUnboundImage(keys []string, authorized map[string]bool) bool {
	return pi.HasUnboundImage(keys, authorized)
}

type piHistoricalImage struct {
	key     string
	caption string
}

func (s *Host) piHistoricalCanvasImages(run *model.CloudAgentExecution) (map[piHistoricalImage]bool, error) {
	session, entries, err := s.repo.CloudAgentPiSession(run.UserID, run.ConversationID)
	if err != nil {
		return nil, err
	}
	if session.AgentConversationBinding != run.AgentConversationBinding || session.CanvasID != run.CanvasID {
		return nil, kernel.BadAuthRequest("Pi 会话与当前业务范围不一致")
	}
	branch, err := cloudAgentPiActiveBranch(entries, session.ActiveLeafID)
	if err != nil {
		return nil, err
	}
	owners := make(map[string]string, len(entries))
	for _, entry := range entries {
		owners[entry.EntryID] = entry.RunID
	}
	values, err := pi.HistoricalCanvasImages(branch, owners, run.ID)
	if err != nil {
		return nil, err
	}
	historical := make(map[piHistoricalImage]bool, len(values))
	for image, value := range values {
		historical[piHistoricalImage{key: image.Key, caption: image.Caption}] = value
	}
	return historical, nil
}

func projectUnboundPiHistoricalImages(canonical canonicalAgentRequest, historical map[piHistoricalImage]bool, authorized map[string]bool) (canonicalAgentRequest, error) {
	values := make(map[vision.HistoricalImage]bool, len(historical))
	for image, value := range historical {
		values[vision.HistoricalImage{Key: image.key, Caption: image.caption}] = value
	}
	return canvasruntime.ProjectHistoricalImages(canonical, values, authorized)
}

func projectCloudAgentVisionRequest(canonical canonicalAgentRequest, budget cloudAgentVisionBatchBudget, delivered ...map[string]string) (canonicalAgentRequest, []cloudAgentImageInspection) {
	return canvasruntime.ProjectVisionRequest(canonical, budget.MaxImages, budget.MaxCost, delivered...)
}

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
		state.Canonical.Messages = append(state.Canonical.Messages, map[string]any{"role": "user", "content": canvasruntime.VisionContentParts(batch...)})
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
			nodes = canvasruntime.VisionNodesFromDoc(doc)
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
			projected, err := vision.AppendDeliveryMessages(mediaJSON(canonical.Messages), mediaJSON(batch), notes)
			if err != nil {
				return err
			}
			next, err := vision.ApplyProjection(canonical.Messages, vision.MessageProjection{AppendMessages: projected.AppendMessages}, canvasruntime.VisionTranscriptHost())
			if err != nil {
				return err
			}
			canonical.Messages = next
			for _, delivery := range projected.Deliveries {
				state.VisionProjectedImages = append(state.VisionProjectedImages, cloudAgentVisionDelivery{NodeID: delivery.NodeID, SHA256: delivery.SHA256, Signature: delivery.Signature})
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

func (s *Host) cloudAgentVisionReferences(req CloudAgentRequest) (generation.TextReferenceConfig, error) {
	if s == nil || s.repo == nil {
		return generation.TextReferenceConfig{}, kernel.BadAuthRequest("看图需要指定支持图片输入的渠道模型")
	}
	return runops.ResolveVisionReferences(s.repo, func(item *model.ChannelModel) (*generation.ModelCapabilityConfig, error) {
		return agentNormalizedCapability(s.ModelRuntime, item)
	}, textVisionSupported, req.ChannelID, req.ChannelModelKey)
}

func (state *cloudAgentRuntime) markCanvasImageInspection(nodeID string, attached bool, signature string) {
	if state == nil {
		return
	}
	ledger := state.mediaVisionLedger()
	ledger.Mark(nodeID, attached, signature)
	state.adoptMediaVisionLedger(ledger)
	if attached {
		state.noteCanvasImageAttachment(nodeID, signature)
	}
}

func (state *cloudAgentRuntime) countCanvasImageAttachment(nodeID string) {
	if state == nil {
		return
	}
	ledger := state.mediaVisionLedger()
	ledger.CountAttachment(nodeID)
	state.adoptMediaVisionLedger(ledger)
}

func (state *cloudAgentRuntime) cloudAgentNoteImageDelivery(nodeID string) {
	if state == nil {
		return
	}
	ledger := state.mediaVisionLedger()
	ledger.NoteDelivery(nodeID)
	state.adoptMediaVisionLedger(ledger)
}

func (state *cloudAgentRuntime) cloudAgentRecordImageObservations(text string, hasToolCalls bool) int {
	if state == nil {
		return 0
	}
	ledger := state.mediaVisionLedger()
	count := ledger.Record(text, hasToolCalls)
	state.adoptMediaVisionLedger(ledger)
	return count
}

func (state *cloudAgentRuntime) cloudAgentImageObservation(nodeID string) string {
	return state.cloudAgentImageObservationFor(nodeID, "")
}

func (state *cloudAgentRuntime) cloudAgentImageObservationFor(nodeID, signature string) string {
	if state == nil {
		return ""
	}
	ledger := state.mediaVisionLedger()
	observation := ledger.Observe(nodeID, signature)
	state.adoptMediaVisionLedger(ledger)
	return observation
}

func (state *cloudAgentRuntime) cloudAgentImageObservations() map[string]string {
	notes := state.mediaVisionLedger().Notes()
	if notes == nil {
		return nil
	}
	result := make(map[string]string, len(notes))
	for _, note := range notes {
		result[note.NodeID] = note.Text
	}
	return result
}

func (state *cloudAgentRuntime) cloudAgentSettleImageDelivery(delivered map[string]bool, images int) {
	if state == nil {
		return
	}
	ledger := state.mediaVisionLedger()
	ids := make([]string, 0, len(delivered))
	for id, attached := range delivered {
		if attached {
			ids = append(ids, id)
		}
	}
	ledger.SettleDelivery(ids, images)
	state.adoptMediaVisionLedger(ledger)
}

func (state *cloudAgentRuntime) cloudAgentSingleImageBatch() bool {
	if state == nil || len(state.PendingImageObservations) != 1 {
		return false
	}
	return state.AgentImagesInContext <= 1
}

func cloudAgentImageReceipt(text string) map[string]any {
	start := strings.Index(text, "{")
	if start < 0 {
		return nil
	}
	var receipt map[string]any
	if json.NewDecoder(strings.NewReader(text[start:])).Decode(&receipt) != nil {
		return nil
	}
	return receipt
}

func (state *cloudAgentRuntime) cloudAgentRecordImageDeliverySHA(canonical canonicalAgentRequest) {
	if state.DeliveredImageSHAs == nil {
		state.DeliveredImageSHAs = map[string]string{}
	}
	for nodeID, sha := range canvasruntime.DeliveredImageSHA256(canonical.Messages) {
		state.DeliveredImageSHAs[nodeID] = sha
	}
	if state.DeliveredImageComparisons == nil {
		state.DeliveredImageComparisons = map[string]string{}
	}
	for _, message := range canonical.Messages {
		if stringValue(message["role"]) != "user" {
			continue
		}
		parts, _ := message["content"].([]any)
		for index, raw := range parts {
			part, _ := raw.(map[string]any)
			if index == 0 || stringValue(part["type"]) != "image_url" {
				continue
			}
			caption, _ := parts[index-1].(map[string]any)
			receipt := cloudAgentImageReceipt(stringValue(caption["text"]))
			if id, sha := stringValue(receipt["comparisonId"]), stringValue(receipt["sha256"]); id != "" && receipt["forceImage"] == true && cloudAgentSHA256(sha) {
				state.DeliveredImageComparisons[id] = sha
			}
		}
	}
}

func cloudAgentStageImageInspection(state *cloudAgentRuntime, inspection cloudAgentImageInspection) {
	if state == nil {
		return
	}
	state.PendingImageInspections = append(state.PendingImageInspections, inspection)
}

func (state *cloudAgentRuntime) mediaVisionLedger() *mediaflow.ObservationLedger {
	if state == nil {
		return nil
	}
	snapshot := mediaflow.ObservationSnapshot{Calls: state.ImageInspectCalls, Pending: state.PendingImageObservations, ImagesInContext: state.AgentImagesInContext}
	if state.ImageInspectCounts != nil {
		snapshot.Counts = make([]mediaflow.ObservationCount, 0, len(state.ImageInspectCounts))
	}
	for id, count := range state.ImageInspectCounts {
		snapshot.Counts = append(snapshot.Counts, mediaflow.ObservationCount{NodeID: id, Count: count})
	}
	if state.ImageObservations != nil {
		snapshot.Observations = make([]mediaflow.ObservationEntry, 0, len(state.ImageObservations))
	}
	for id, observation := range state.ImageObservations {
		snapshot.Observations = append(snapshot.Observations, mediaflow.ObservationEntry{NodeID: id, Observation: observation})
	}
	if state.ImageObservationSignatures != nil {
		snapshot.Signatures = make([]mediaflow.ObservationSignature, 0, len(state.ImageObservationSignatures))
	}
	for id, signature := range state.ImageObservationSignatures {
		snapshot.Signatures = append(snapshot.Signatures, mediaflow.ObservationSignature{NodeID: id, Signature: signature})
	}
	return mediaflow.NewObservationLedger(snapshot)
}

func (state *cloudAgentRuntime) adoptMediaVisionLedger(ledger *mediaflow.ObservationLedger) {
	if state == nil || ledger == nil {
		return
	}
	snapshot := ledger.Snapshot()
	state.ImageInspectCounts = nil
	if snapshot.Counts != nil {
		state.ImageInspectCounts = make(map[string]int, len(snapshot.Counts))
	}
	for _, entry := range snapshot.Counts {
		state.ImageInspectCounts[entry.NodeID] = entry.Count
	}
	state.ImageObservations = nil
	if snapshot.Observations != nil {
		state.ImageObservations = make(map[string]cloudAgentImageObservation, len(snapshot.Observations))
	}
	for _, entry := range snapshot.Observations {
		state.ImageObservations[entry.NodeID] = entry.Observation
	}
	state.ImageObservationSignatures = nil
	if snapshot.Signatures != nil {
		state.ImageObservationSignatures = make(map[string]string, len(snapshot.Signatures))
	}
	for _, entry := range snapshot.Signatures {
		state.ImageObservationSignatures[entry.NodeID] = entry.Signature
	}
	state.ImageInspectCalls = snapshot.Calls
	state.PendingImageObservations, state.AgentImagesInContext = snapshot.Pending, snapshot.ImagesInContext
}

var errCloudAgentImageInspectionBudget = mediaflow.ErrInspectionBudget

const cloudAgentImageInspectionBudgetMessage = "本轮识图调用已达到安全上限（额度按画布图片节点数动态分配），为避免继续消耗模型额度，本轮已停止。请减少重复识图后重新发起。"

func cloudAgentImageMessageNodeIDs(message map[string]any) []string {
	parts, ok := message["content"].([]any)
	if !ok {
		return nil
	}
	nodes := make([]string, 0, len(parts))
	for _, value := range parts {
		part, _ := value.(map[string]any)
		text := stringField(part, "text")
		index := strings.Index(text, `"nodeId":"`)
		if index < 0 {
			continue
		}
		rest := text[index+len(`"nodeId":"`):]
		end := strings.Index(rest, `"`)
		if end <= 0 {
			continue
		}
		nodeID := rest[:end]
		if nodeID == "" || cloudAgentContainsString(nodes, nodeID) {
			continue
		}
		nodes = append(nodes, nodeID)
	}
	return nodes
}
func (state *cloudAgentRuntime) cloudAgentImageInspectionCalls() int {
	return state.mediaVisionLedger().InspectionCalls()
}
func (state *cloudAgentRuntime) noteCanvasImageAttachment(nodeID, signature string) {
	state.cloudAgentImageObservationFor(nodeID, signature)
	if signature != "" {
		if state.ImageObservationSignatures == nil {
			state.ImageObservationSignatures = map[string]string{}
		}
		state.ImageObservationSignatures[nodeID] = signature
	}
	for index := range state.CreativeAnchor.ReferenceAssets {
		asset := &state.CreativeAnchor.ReferenceAssets[index]
		if asset.NodeID != nodeID {
			continue
		}
		if observation := state.cloudAgentImageObservationFor(nodeID, signature); observation != "" {
			asset.VisualIdentity = "inspected"
			asset.RequiresVisualInspection = false
			asset.ObservationStatus = "observed"
			asset.VisualNote = observation
			continue
		}
		asset.VisualIdentity = "unknown"
		asset.RequiresVisualInspection = true
		asset.ObservationStatus = "unobserved"
		asset.VisualNote = ""
	}
	state.cloudAgentNoteImageDelivery(nodeID)
}

func cloudAgentImageContentParts(inspections ...cloudAgentImageInspection) []any {
	return canvasruntime.VisionContentParts(inspections...)
}
