package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"strings"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	projectagent "yingce/backend/internal/project/agentadapter"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"

	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
)

// Groups survive process recovery. A comparison is admitted as a unit.
type cloudAgentVisionGroup struct {
	Images []cloudAgentImageInspection `json:"images,omitempty"`
	Issue  string                      `json:"issue,omitempty"`
}

type cloudAgentVisionDelivery struct {
	NodeID    string `json:"nodeId"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"`
}

func cloudAgentFlushPendingImages(state *cloudAgentRuntime) bool {
	if state == nil || len(state.PendingImageInspections) == 0 && !state.VisionRequestTail {
		return false
	}
	inspections := state.PendingImageInspections
	state.PendingImageInspections = nil
	if state.VisionRequestTail {
		if state.PiToolBatchTaskID != "" && state.VisionQueuedBatchID == state.PiToolBatchTaskID {
			return false
		}
		state.VisionQueuedBatchID = state.PiToolBatchTaskID
		return state.queueVisionBatch(inspections)
	}
	for _, batch := range planCloudAgentVisionBatches(inspections, state.VisionBatchBudget) {
		state.Canonical.Messages = append(state.Canonical.Messages,
			map[string]any{"role": "user", "content": cloudAgentImageContentParts(batch...)})
	}
	return true
}

func (state *cloudAgentRuntime) queueVisionBatch(inspections []cloudAgentImageInspection) bool {
	var comparison cloudAgentVisionGroup
	var ordinary []cloudAgentVisionGroup
	compared := map[string]bool{}
	seen := map[string]bool{}
	for _, inspection := range inspections {
		nodeID := stringField(inspection.Receipt, "nodeId")
		if inspection.Receipt["purpose"] != "compare" {
			key := nodeID + "\x00" + inspection.ResourceSHA
			if !seen[key] {
				ordinary = append(ordinary, cloudAgentVisionGroup{Images: []cloudAgentImageInspection{inspection}})
				seen[key] = true
			}
			continue
		}
		if !compared[nodeID] {
			comparison.Images = append(comparison.Images, inspection)
			compared[nodeID] = true
		}
	}
	if targets := cloudAgentVisionComparisonTargets(state.Calls); len(targets) > 0 {
		if len(compared) < 2 || len(compared) != len(targets) {
			comparison.Images = nil
			comparison.Issue = "对比未附图：请在同一工具批次为所有待对比节点请求 purpose=compare，且所有图片都须可读取。"
		}
		state.VisionQueue = append(state.VisionQueue, comparison)
	}
	for _, group := range ordinary {
		if comparison.Issue != "" || !compared[stringField(group.Images[0].Receipt, "nodeId")] {
			state.VisionQueue = append(state.VisionQueue, group)
		}
	}
	return len(ordinary) > 0 || len(comparison.Images) > 0 || comparison.Issue != ""
}

func cloudAgentVisionComparisonTargets(calls []cloudAgentCall) map[string]bool {
	targets := map[string]bool{}
	for _, call := range calls {
		if call.Function.Name != "canvas_inspect_image" {
			continue
		}
		var args struct {
			NodeID  string `json:"nodeId"`
			Purpose string `json:"purpose"`
		}
		if json.Unmarshal([]byte(call.Function.Arguments), &args) == nil && args.Purpose == "compare" {
			targets[args.NodeID] = true
		}
	}
	return targets
}

func cloudAgentVisionRefresh(state *cloudAgentRuntime, refresh bool, purpose string) bool {
	return refresh || state != nil && state.VisionRequestTail && purpose == "compare"
}

func cloudAgentReuseDeliveredImage(state *cloudAgentRuntime, cacheKey, nodeID, sha, signature string) bool {
	return state.ImageInspectionReads[cacheKey] > 0 && state.DeliveredImageSHAs[nodeID] == sha &&
		(!state.VisionRequestTail || state.cloudAgentImageObservationFor(nodeID, signature) != "")
}

func (state *cloudAgentRuntime) settleVisionProjection(accepted bool) {
	if accepted {
		state.VisionQueue = state.VisionQueue[min(state.VisionProjectedGroups, len(state.VisionQueue)):]
		if len(state.VisionProjectedImages) > 0 && state.DeliveredImageSHAs == nil {
			state.DeliveredImageSHAs = map[string]string{}
		}
		for _, image := range state.VisionProjectedImages {
			state.countCanvasImageAttachment(image.NodeID)
			state.noteCanvasImageAttachment(image.NodeID, image.Signature)
			state.DeliveredImageSHAs[image.NodeID] = image.SHA256
		}
	}
	state.VisionProjectedGroups = 0
	state.VisionProjectedImages = nil
}

// Model-facing attachments come from server-owned tool results. Recheck the
// current node binding because a user can replace or unlink it while a run waits.
func (s *Service) piProjectVisionTail(run *model.CloudAgentExecution, state *cloudAgentRuntime, canonical *canonicalAgentRequest) ([]providerMedia, error) {
	if len(state.VisionQueue) == 0 && len(cloudAgentCanonicalImageKeys(canonical)) == 0 {
		return nil, nil
	}
	if len(state.VisionQueue) == 0 {
		return s.piLegacyModelStepImageReferences(run, state, canonical)
	}
	canvas, _, doc, err := s.repo.CanvasDocumentMap(run.UserID, state.Request.CanvasID)
	if err != nil {
		return nil, err
	}
	nodes := cloudAgentVisionNodesFromDoc(doc)
	budget, err := s.cloudAgentVisionBatchBudget(state.Request)
	if err != nil {
		return nil, err
	}
	// Old histories can still contain images. Their authorization and limits
	// apply independently of queued tool images.
	legacy, err := s.piLegacyModelStepImageReferences(run, state, canonical)
	if err != nil {
		return nil, err
	}
	legacyCost := 0
	for _, image := range legacy {
		legacyCost += cloudAgentVisionImageCost(cloudAgentImageInspection{Receipt: map[string]any{"bytes": image.Bytes, "width": image.Width, "height": image.Height}})
	}
	limits, err := s.cloudAgentVisionReferences(state.Request)
	if err != nil {
		return nil, err
	}
	batch, notes, consumed := selectPiVisionTail(state.VisionQueue, budget, len(cloudAgentCanonicalImageKeys(canonical)), legacyCost, func(group cloudAgentVisionGroup) string {
		return s.verifyPiVisionGroup(run.UserID, canvas.ProjectID, group, nodes, limits.MaxImageBytes, state)
	})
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
	return s.cloudAgentAuthorizedImageReferences(run.UserID, state.Request, canonical, nil)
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

func (s *Service) verifyPiVisionGroup(userID, projectID string, group cloudAgentVisionGroup, nodes map[string]map[string]any, maxBytes int64, state *cloudAgentRuntime) string {
	for _, item := range group.Images {
		nodeID := stringField(item.Receipt, "nodeId")
		if state.cloudAgentImageInspectionCount(nodeID) >= cloudAgentMaxImageInspectionsPerRun {
			return fmt.Sprintf("本组未附图：节点 %s 已达到本轮附图上限。", nodeID)
		}
		raw, _, err := canvasruntime.ReadMediaReference(s.repo, userID, projectID, mediaJSON(nodes[nodeID]))
		var ref struct {
			StorageKey string `json:"storageKey"`
			Bytes      int64  `json:"bytes"`
		}
		if err == nil {
			err = json.Unmarshal(raw, &ref)
		}
		if err != nil || ref.StorageKey != item.ImageURL {
			return fmt.Sprintf("本组未附图：节点 %s 的图片已更换、解绑或不可用。需要观察时请重新读取目标节点。", nodeID)
		}
		if provider.ValidateVisionImageSize(ref.Bytes, maxBytes) != nil {
			return fmt.Sprintf("本组未附图：节点 %s 超出当前渠道图片大小限制或大小不可用。", nodeID)
		}
	}
	return group.Issue
}

func selectPiVisionTail(groups []cloudAgentVisionGroup, budget cloudAgentVisionBatchBudget, usedImages, usedCost int, validate func(cloudAgentVisionGroup) string) (batch []cloudAgentImageInspection, notes []string, consumed int) {
	for _, group := range groups {
		cost := 0
		for _, item := range group.Images {
			cost += cloudAgentVisionImageCost(item)
		}
		issue := validate(group)
		switch {
		case issue != "":
			notes = append(notes, issue)
		case len(group.Images) > budget.MaxImages || cost > budget.MaxCost:
			notes = append(notes, fmt.Sprintf("本组未附图：需同批发送 %d 张、成本 %d，当前单次最多 %d 张、成本 %d。请说明限制或改用支持该批次的渠道。",
				len(group.Images), cost, budget.MaxImages, budget.MaxCost))
		case usedImages+len(group.Images) > budget.MaxImages || usedCost+cost > budget.MaxCost:
			if len(batch) > 0 {
				return batch, append(notes, "还有图片待后续批次附送，本次仅依据实际随请求提供的图片观察。"), consumed
			}
			notes = append(notes, "本组未附图：请求中的其他图片占用了预算，无法同时发送本组全部图片。")
		default:
			batch = append(batch, group.Images...)
			usedImages += len(group.Images)
			usedCost += cost
		}
		consumed++
	}
	return batch, notes, consumed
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

func (s *Service) prepareCloudAgentInternalMedia(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, args cloudAgentMediaArgs) (CreateTaskRequest, *cloudAgentMediaPlan, error) {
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

func (s *Service) bindCloudAgentInternalSelection(userID string, args *cloudAgentMediaArgs) error {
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

func (s *Service) advanceCloudAgentMediaBatchControl(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if s == nil || s.AgentMedia == nil {
		return mediaflow.ErrUnavailable
	}
	snapshot, err := s.AgentMediaSnapshot(run)
	if err != nil {
		return err
	}
	return s.AgentMedia.ControlBatch(snapshot, call)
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

func (s *Service) startCloudAgentMediaBatch(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if s == nil || s.AgentMedia == nil {
		return mediaflow.ErrUnavailable
	}
	snapshot, err := s.AgentMediaSnapshot(run)
	if err != nil {
		return err
	}
	return s.AgentMedia.StartApprovedBatch(snapshot, call)
}

func (s *Service) startCloudAgentMediaBatchRunner(userID, runID string) {
	if s == nil || s.AgentMedia == nil {
		return
	}
	if err := s.AgentMedia.StartBatchRunner(userID, runID); err != nil {
		log.Printf("[Agent] media runner registration failed run=%s: %v", runID, err)
	}
}

func (s *Service) runCloudAgentMediaBatch(ctx context.Context, userID, runID string) error {
	if s == nil || s.AgentMedia == nil {
		return mediaflow.ErrUnavailable
	}
	return s.AgentMedia.RunBatch(ctx, userID, runID)
}

func (s *Service) stepCloudAgentMediaBatch(ctx context.Context, userID, runID string) (bool, error) {
	if s == nil || s.AgentMedia == nil {
		return false, mediaflow.ErrUnavailable
	}
	return s.AgentMedia.StepBatch(ctx, userID, runID)
}

func (s *Service) prepareCloudAgentBatchItems(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, args cloudAgentMediaBatchArgs, doc map[string]any) ([]cloudAgentMediaBatchPrepared, int64, int, error) {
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
func (s *Service) prepareCloudAgentGenerateItem(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, index int, args cloudAgentMediaArgs) (cloudAgentMediaBatchPrepared, error) {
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
func (s *Service) cloudAgentLegacyPreparedItem(item mediaflow.PreparedItem) (cloudAgentMediaBatchPrepared, error) {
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
