package bootstrap

import (
	"encoding/json"
	"fmt"
	"strings"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/agent/vision"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/repository"
)

type step17AgentImageStore struct {
	repo      *repository.Repository
	character func(*repository.Repository, string, string, json.RawMessage) (string, error)
}

func (s *step17AgentImageStore) ScopedResource(userID, id string) (vision.ScopedResource, error) {
	v, err := s.repo.ResourceForUser(userID, id)
	if err != nil {
		return vision.ScopedResource{}, err
	}
	return vision.ScopedResource{Status: string(v.Status), MimeType: v.MimeType, Size: v.Size, Width: v.Width, Height: v.Height}, nil
}
func (s *step17AgentImageStore) ScopeKeys(userID, business, id string) (map[string]bool, error) {
	authorized := map[string]bool{}
	if business != "canvas" {
		return authorized, nil
	}
	canvas, _, doc, err := s.repo.CanvasDocumentMap(userID, id)
	if err != nil {
		return nil, err
	}
	nodes, _ := doc["nodes"].([]any)
	for _, value := range nodes {
		node, _ := value.(map[string]any)
		meta, _ := node["metadata"].(map[string]any)
		key, _ := meta["storageKey"].(string)
		if strings.HasPrefix(key, "resource:") {
			authorized[key] = true
		}
		if s.character != nil {
			raw, err := json.Marshal(node)
			if err != nil {
				return nil, err
			}
			key, err := s.character(s.repo, userID, canvas.ProjectID, raw)
			if err == nil && key != "" {
				authorized[key] = true
			}
		}
	}
	return authorized, nil
}

var _ vision.ScopedStore = (*step17AgentImageStore)(nil)

// Character resolution and readiness checks stay in the existing owners;
// this host only supplies the current store and projects the resulting key.
func step17AgentCharacterImageKey(tx *repository.Repository, userID, projectID string, raw json.RawMessage) (string, error) {
	if tx == nil {
		return "", vision.ErrScopedUnavailable
	}
	var node map[string]any
	if err := json.Unmarshal(raw, &node); err != nil {
		return "", err
	}
	if !canvasruntime.CloudAgentCharacterNode(node) {
		return "", nil
	}
	reference, _, err := canvasruntime.MediaReference(tx, userID, projectID, raw, step17MediaCharacterHost{})
	if err != nil {
		return "", err
	}
	var result struct {
		StorageKey string `json:"storageKey"`
	}
	if err := json.Unmarshal(reference, &result); err != nil {
		return "", err
	}
	return strings.TrimSpace(result.StorageKey), nil
}

func newStep17AgentImages(repo *repository.Repository, character func(*repository.Repository, string, string, json.RawMessage) (string, error)) (*vision.ScopedRuntime, error) {
	if repo == nil || character == nil {
		return nil, vision.ErrScopedUnavailable
	}
	store := &step17AgentImageStore{repo: repo, character: character}
	return vision.NewScopedRuntime(store, store), nil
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
	projected, err := vision.ProjectHistoricalMessages(mediaJSON(canonical.Messages), values, authorized)
	if err != nil {
		return canonical, err
	}
	canonical.Messages, err = vision.ApplyProjection(canonical.Messages, projected, piVisionTranscriptHost())
	return canonical, err
}

func projectCloudAgentVisionRequest(canonical canonicalAgentRequest, budget cloudAgentVisionBatchBudget, delivered ...map[string]string) (canonicalAgentRequest, []cloudAgentImageInspection) {
	projection, err := vision.ProjectMessages(mediaJSON(canonical.Messages), vision.Budget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}, delivered...)
	images := mediaDecode[[]cloudAgentImageInspection](projection.Inspections, err)
	canonical.Messages = applyCloudAgentVisionProjection(canonical.Messages, projection, nil)
	return canonical, images
}

// piVisionTranscriptHost keeps the host's concrete message values intact while
// vision owns only the positional projection rules.
func piVisionTranscriptHost() vision.TranscriptHost[map[string]any] {
	return vision.TranscriptHost[map[string]any]{
		Clone: func(message map[string]any) map[string]any {
			clone := make(map[string]any, len(message))
			for key, value := range message {
				clone[key] = value
			}
			if parts, ok := message["content"].([]any); ok {
				clone["content"] = append([]any(nil), parts...)
			}
			return clone
		},
		PartCount: func(message map[string]any) int {
			parts, _ := message["content"].([]any)
			return len(parts)
		},
		ReplacePart: func(message map[string]any, index int, content json.RawMessage) (map[string]any, error) {
			parts, ok := message["content"].([]any)
			if !ok || index < 0 || index >= len(parts) {
				return nil, fmt.Errorf("vision part index %d is not a content part", index)
			}
			var part map[string]any
			if err := logicalmodel.DecodeStateJSON(content, &part); err != nil {
				return nil, err
			}
			parts[index] = part
			return message, nil
		},
		DecodeMessage: func(raw json.RawMessage) (map[string]any, error) {
			var message map[string]any
			err := logicalmodel.DecodeStateJSON(raw, &message)
			return message, err
		},
	}
}

// Decode only newly generated values; retain concrete types in the source transcript.
func applyCloudAgentVisionProjection(messages []map[string]any, projection vision.MessageProjection, err error) []map[string]any {
	if err != nil {
		panic(err)
	}
	next, err := vision.ApplyProjection(messages, projection, piVisionTranscriptHost())
	if err != nil {
		panic(err)
	}
	return next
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
			projected, err := vision.AppendDeliveryMessages(mediaJSON(canonical.Messages), mediaJSON(batch), notes)
			if err != nil {
				return err
			}
			next, err := vision.ApplyProjection(canonical.Messages, vision.MessageProjection{AppendMessages: projected.AppendMessages}, piVisionTranscriptHost())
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

func cloudAgentVisionNodesFromDoc(doc map[string]any) map[string]map[string]any {
	nodes := map[string]map[string]any{}
	for _, node := range creationMaps(doc["nodes"]) {
		nodes[stringField(node, "id")] = node
	}
	return nodes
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
	if s == nil || s.repo == nil || req.ChannelID == "" || req.ChannelModelKey == "" {
		return generation.TextReferenceConfig{}, kernel.BadAuthRequest("看图需要指定支持图片输入的渠道模型")
	}
	channelModel, err := s.repo.ChannelModelByKey(req.ChannelID, req.ChannelModelKey)
	if err != nil || channelModel == nil || analytics.NormalizeCapability(channelModel.Capability) != "text" {
		return generation.TextReferenceConfig{}, kernel.BadAuthRequest("看图渠道模型不可用")
	}
	config, err := agentNormalizedCapability(s.ModelRuntime, channelModel)
	if err != nil || config == nil || config.Text == nil || !textVisionSupported(config.Text) {
		return generation.TextReferenceConfig{}, kernel.BadAuthRequest("当前模型未声明图片输入能力")
	}
	return config.Text.References, nil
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
	for nodeID, sha := range deliveredImageSHA256(canonical) {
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
func deliveredImageSHA256(canonical canonicalAgentRequest) map[string]string {
	result, err := vision.DeliveredImageSHA256(mediaJSON(canonical.Messages))
	if err != nil {
		panic(err)
	}
	return result
}
func cloudAgentImageContentParts(inspections ...cloudAgentImageInspection) []any {
	return mediaDecode[[]any](vision.ContentParts(mediaJSON(inspections)))
}
