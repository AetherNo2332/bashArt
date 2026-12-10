package bootstrap

import (
	"encoding/json"
	"fmt"
	"strings"
	agentruntime "yingce/backend/internal/agent/runtime"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/provider"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// cloudAgentStepTimeoutError 是一次画布 Agent 模型调用被单步墙钟掐断时写进任务错误的标记。
// 秒级超时与文本任务超时使用同一标记，运行期据此终止整轮 Agent。
const cloudAgentStepTimeoutError = agentruntime.StepTimeoutMessage

func (s *Host) AgentTaskModelOperation(task *model.Task) bool {
	return cloudAgentModelOperation(task)
}
func (s *Host) AgentTaskTimeoutMessage() string { return cloudAgentStepTimeoutError }

// cloudAgentModelOperation 判断任务是不是"画布 Agent 的一次模型调用"：根任务（第一步）、
// 后续每一步、以及上下文压缩调用都属于同一类，都要按单步口径计时（压缩调用同样可能
// 卡在长时间无输出上，不能没有墙钟）。
func cloudAgentModelOperation(task *model.Task) bool {
	return task != nil && agentruntime.ModelOperation(task.Operation)
}
func cloudAgentStepTimedOut(task *model.Task) bool {
	return task != nil && agentruntime.StepTimedOut(cloudAgentFailureFacts(task))
}

// 普通模型步超时终止运行，保留清理标记以收尾子任务与预留额度。
// Pi 原生摘要超时由压缩完成路径提交确定性裁切检查点。
func (s *Host) failCloudAgentStepTimeout(run *model.CloudAgentExecution, state *cloudAgentRuntime, task *model.Task) error {
	text, reason := cloudAgentModelFailure(task)
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		transition := agentruntime.PlanStepTimeout(task.ID, text, reason)
		decision := transition.Decision
		current.Status, current.FailureMessage, current.CleanupPending = decision.Status, decision.FailureMessage, decision.CleanupPending
		state.PiModelFailureTaskID, state.PiModelFailureNudge = decision.FailureTaskID, decision.FailureNudge
		if transition.ClearApproval {
			state.Approval = nil
		}
		cloudAgentDropInterjections(run.ID, decision.DropInterjectionReason, state)
		state.event(run.ID, transition.Event.Kind, contextMetricResult(transition.Event.Payload, nil))
		return cloudAgentSave(current, state)
	})
}

const cloudAgentToolOperationTimeout = agentscheduler.ToolOperationTimeout

func (s *Host) recordCloudAgentOperationTimeoutReceipt(op *model.AgentToolOperation) bool {
	return s.AgentOperationsRuntime.RecordTimeout(op)
}

type cloudAgentReceiptExistsError struct {
}

func (e *cloudAgentReceiptExistsError) Error() string {
	return "tool receipt already exists"
}

func (s *Host) AgentOperationTimeoutReceipt(op *model.AgentToolOperation) bool {
	if op == nil {
		return false
	}
	run, err := s.repo.CloudAgent(op.UserID, op.RunID)
	if err != nil || !agentscheduler.TimeoutRunEligible(run.Status) {
		return false
	}
	written := false
	_ = s.repo.MutateCloudAgent(op.UserID, op.RunID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state, err := cloudAgentDecode(current)
		if err != nil {
			return err
		}
		if !agentscheduler.TimeoutCallEligible(agentOperationView(&state, op.TaskID, op.CallID), op) {
			return &cloudAgentReceiptExistsError{}
		}
		cloudAgentRecordToolResult(current, &state, state.Calls[state.CallIndex], nil, kernel.BadAuthRequest("工具执行超时：本次调用未完成，如需继续请重新提交"))
		if err := cloudAgentSave(current, &state); err != nil {
			return err
		}
		written = true
		return nil
	})
	return written
}

type cloudAgentMediaPlan struct {
	service             *Host
	Args                cloudAgentMediaArgs
	CallID              string
	TransientReferences map[string]cloudAgentTransientReference
	CurrentTitle        string   `json:"currentTitle,omitempty"`
	CurrentVersion      string   `json:"currentVersion,omitempty"`
	Consumers           []string `json:"consumers,omitempty"`
	// Prepared is checkpointed separately for auto mode and approval mode.
	Prepared *cloudAgentPreparedMedia `json:"-"`
}

func cloudAgentMediaDocument(repo *repository.Repository, userID, canvasID string, args cloudAgentMediaArgs, transient map[string]cloudAgentTransientReference, services ...*Host) (*model.CanvasProject, map[string]any, map[string]any, error) {
	svc := firstService(services...)
	if svc == nil || svc.AgentMediaForStore == nil {
		return nil, nil, nil, mediaflow.ErrUnavailable
	}
	runtime, err := svc.AgentMediaForStore(repo)
	if err != nil {
		return nil, nil, nil, err
	}
	if runtime == nil {
		return nil, nil, nil, mediaflow.ErrUnavailable
	}
	next, err := cloudAgentMediaDomainArgs(args)
	if err != nil {
		return nil, nil, nil, err
	}
	raw, err := json.Marshal(transient)
	if err != nil {
		return nil, nil, nil, err
	}
	document, references, err := runtime.AdmitDocument(userID, canvasID, next, raw)
	if err != nil {
		return nil, nil, nil, err
	}
	var doc, refs map[string]any
	if err := json.Unmarshal(document.Raw, &doc); err != nil {
		return nil, nil, nil, err
	}
	if err := json.Unmarshal(references, &refs); err != nil {
		return nil, nil, nil, err
	}
	canvas, err := repo.CanvasProjectForUser(userID, canvasID)
	return canvas, doc, refs, err
}

func validateCloudAgentMediaArgs(a cloudAgentMediaArgs, state *cloudAgentRuntime) error {
	if state == nil {
		return mediaflow.ErrUnavailable
	}
	args, err := cloudAgentMediaDomainArgs(a)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return mediaflow.ValidateArgs(args, raw)
}
func validateCloudAgentMediaReferences(mode string, refs map[string]any) error {
	raw, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	return mediaflow.ValidateReferences(mode, raw)
}

func lenAnySlice(value any) int {
	switch items := value.(type) {
	case []any:
		return len(items)
	case []map[string]any:
		return len(items)
	default:
		return 0
	}
}

func cloudAgentMediaOperation(mode string, refs map[string]any) string {
	return cp.DeriveOperation(cp.Capability(mode), "", cp.ReferencesFromTaskInput(refs))
}

func (s *Host) fillCloudAgentMediaSnapshotHash(userID, canvasID string, a *cloudAgentMediaArgs) error {
	if a == nil || strings.TrimSpace(a.SnapshotHash) != "" {
		return nil
	}
	_, _, doc, err := s.repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return err
	}
	a.SnapshotHash = cloudAgentMediaContentHash(doc)
	return nil
}

// Called inside the same transaction as the task, charge reservation and Agent checkpoint.
func createCloudAgentMediaNode(repo *repository.Repository, userID, canvasID string, plan *cloudAgentMediaPlan, task *model.Task, policy platform.RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) error {
	_, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return err
	}
	if err := canvasruntime.ValidateCloudAgentReferenceMigration(doc); err != nil {
		return err
	}
	if plan == nil || plan.service == nil || plan.service.AgentMediaForStore == nil {
		return mediaflow.ErrUnavailable
	}
	runtime, err := plan.service.AgentMediaForStore(repo)
	if err != nil {
		return err
	}
	if runtime == nil {
		return mediaflow.ErrUnavailable
	}
	next, err := cloudAgentMediaDomainPlan(plan)
	if err != nil {
		return err
	}
	return runtime.CreateBoundNode(userID, canvasID, next, task)
}

// Project approved config and task state into the caller's command document.
func projectCloudAgentMediaNode(repo *repository.Repository, userID, canvasID string, doc, refs map[string]any, plan *cloudAgentMediaPlan, task *model.Task) error {
	if plan == nil || plan.service == nil || plan.service.AgentMediaForStore == nil {
		return mediaflow.ErrUnavailable
	}
	runtime, err := plan.service.AgentMediaForStore(repo)
	if err != nil {
		return err
	}
	if runtime == nil {
		return mediaflow.ErrUnavailable
	}
	next, err := cloudAgentMediaDomainPlan(plan)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	references, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	result, err := runtime.ProjectBoundDocument(userID, canvasID, raw, references, next, task)
	if err != nil {
		return err
	}
	var updated map[string]any
	if err := json.Unmarshal(result, &updated); err != nil {
		return err
	}
	clear(doc)
	for key, value := range updated {
		doc[key] = value
	}
	return nil
}

type cloudAgentMediaWritebackError struct {
	error
	reason string
}

func (e *cloudAgentMediaWritebackError) Unwrap() error { return e.error }

func completeCloudAgentMediaNode(repo *repository.Repository, userID, canvasID, targetNodeID string, task *model.Task, policy platform.RuntimePolicySetting, services ...*Host) (string, error) {
	svc := firstService(services...)
	if svc == nil || svc.AgentMediaForStore == nil {
		return "", mediaflow.ErrUnavailable
	}
	runtime, err := svc.AgentMediaForStore(repo)
	if err != nil {
		return "", err
	}
	if runtime == nil {
		return "", mediaflow.ErrUnavailable
	}
	nodeID, err := runtime.CompleteBoundNode(userID, canvasID, targetNodeID, task)
	if reason := mediaflow.WritebackReason(err); reason != "" {
		return nodeID, &cloudAgentMediaWritebackError{error: err, reason: reason}
	}
	return nodeID, err
}

func cloudAgentReference(repo *repository.Repository, userID string, node map[string]any) (map[string]any, string, error) {
	raw, field, err := canvasruntime.MediaPlainReference(repo, userID, mediaJSON(node))
	if err != nil {
		return nil, "", err
	}
	var result map[string]any
	err = json.Unmarshal(raw, &result)
	return result, field, err
}
func cloudAgentMediaTargetIssue(node map[string]any, nodeType string) (string, string) {
	return canvasruntime.MediaTargetIssue(mediaJSON(node), nodeType)
}
func cloudAgentMediaConnections(edges []map[string]any, a cloudAgentMediaArgs) []map[string]any {
	return mediaDecode[[]map[string]any](canvasruntime.MediaConnections(mediaJSON(edges), mediaDependencyArgs(a)), nil)
}

func cloudAgentMediaDomainArgs(a cloudAgentMediaArgs) (mediaflow.Args, error) {
	raw, err := json.Marshal(a)
	if err != nil {
		return mediaflow.Args{}, err
	}
	var next mediaflow.Args
	if err := json.Unmarshal(raw, &next); err != nil {
		return next, err
	}
	next.DraftRunID, next.ResolvedBindings = a.DraftRunID, a.ResolvedBindings
	for id, version := range a.CharacterVersions {
		next.Characters = append(next.Characters, mediaflow.Character{NodeID: id, VersionID: version})
	}
	if a.Prepared != nil {
		raw, err := json.Marshal(a.Prepared)
		if err != nil {
			return next, err
		}
		next.Prepared = &mediaflow.Prepared{}
		if err := json.Unmarshal(raw, next.Prepared); err != nil {
			return next, err
		}
	}
	return next, nil
}
func cloudAgentMediaDomainPlan(plan *cloudAgentMediaPlan) (mediaflow.Plan, error) {
	if plan == nil {
		return mediaflow.Plan{}, mediaflow.ErrUnavailable
	}
	args, err := cloudAgentMediaDomainArgs(plan.Args)
	if err != nil {
		return mediaflow.Plan{}, err
	}
	transient, err := json.Marshal(plan.TransientReferences)
	if err != nil {
		return mediaflow.Plan{}, err
	}
	return mediaflow.Plan{Args: args, CallID: plan.CallID, TransientReferences: transient, CurrentTitle: plan.CurrentTitle, CurrentVersion: plan.CurrentVersion, Consumers: plan.Consumers}, nil
}

func cloudAgentMediaAdoptDomainArgs(target *cloudAgentMediaArgs, next mediaflow.Args) error {
	if target == nil {
		return mediaflow.ErrUnavailable
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return err
	}
	target.DraftRunID, target.ResolvedBindings = next.DraftRunID, next.ResolvedBindings
	target.CharacterVersions = map[string]string{}
	target.CharacterLabels = nil
	for _, character := range next.Characters {
		target.CharacterVersions[character.NodeID] = character.VersionID
		target.CharacterLabels = append(target.CharacterLabels, fmt.Sprintf("%s（第%d版）", character.Name, character.Version))
	}
	target.Prepared = nil
	if next.Prepared != nil {
		raw, err := json.Marshal(next.Prepared)
		if err != nil {
			return err
		}
		target.Prepared = &cloudAgentPreparedMedia{}
		if err := json.Unmarshal(raw, target.Prepared); err != nil {
			return err
		}
	}
	return nil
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

func cloudAgentObservationSignature(reference map[string]any) string {
	if reference == nil {
		return ""
	}
	return provider.VisionObservationSignature(stringValue(reference["storageKey"]), reference["width"], reference["height"])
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
