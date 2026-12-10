package bootstrap

import (
	"encoding/json"
	"fmt"
	"time"
	"yingce/backend/internal/agent/pi"
	agentvision "yingce/backend/internal/agent/vision"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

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

func piHistoryImageAt(parts []any, index int) piHistoricalImage {
	encoded := make([]json.RawMessage, 0, len(parts))
	for _, part := range parts {
		raw, _ := json.Marshal(part)
		encoded = append(encoded, raw)
	}
	image := agentvision.HistoricalImageAt(encoded, index)
	return piHistoricalImage{key: image.Key, caption: image.Caption}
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
	values := make(map[agentvision.HistoricalImage]bool, len(historical))
	for image, value := range historical {
		values[agentvision.HistoricalImage{Key: image.key, Caption: image.caption}] = value
	}
	projected, err := agentvision.ProjectHistoricalMessages(mediaJSON(canonical.Messages), values, authorized)
	if err != nil {
		return canonical, err
	}
	canonical.Messages, err = agentvision.ApplyProjection(canonical.Messages, projected, piVisionTranscriptHost())
	return canonical, err
}

func projectCloudAgentVisionRequest(canonical canonicalAgentRequest, budget cloudAgentVisionBatchBudget, delivered ...map[string]string) (canonicalAgentRequest, []cloudAgentImageInspection) {
	projection, err := agentvision.ProjectMessages(mediaJSON(canonical.Messages), agentvision.Budget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}, delivered...)
	images := mediaDecode[[]cloudAgentImageInspection](projection.Inspections, err)
	canonical.Messages = applyCloudAgentVisionProjection(canonical.Messages, projection, nil)
	return canonical, images
}

// piVisionTranscriptHost keeps the host's concrete message values intact while
// vision owns only the positional projection rules.
func piVisionTranscriptHost() agentvision.TranscriptHost[map[string]any] {
	return agentvision.TranscriptHost[map[string]any]{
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

type cloudAgentModelIntentArgs struct {
	Mode               string   `json:"mode"`
	ReferenceNodeIDs   []string `json:"referenceNodeIds"`
	StoryboardNodeID   string   `json:"storyboardNodeId"`
	StoryboardRowID    string   `json:"storyboardRowId"`
	StoryboardRowIDs   []string `json:"storyboardRowIds"`
	Size               string   `json:"size"`
	Quality            string   `json:"quality"`
	ImageResolution    string   `json:"imageResolution"`
	ImageParameters    string   `json:"imageParameters"`
	DurationSeconds    int      `json:"durationSeconds"`
	VideoGenerateAudio *bool    `json:"videoGenerateAudio"`
	View               string   `json:"view"`
	Offset             int      `json:"offset"`
	Limit              int      `json:"limit"`
	DetailSelectionIDs []string `json:"detailSelectionIds"`
}

// Decode only newly generated values; retain concrete types in the source transcript.
func applyCloudAgentVisionProjection(messages []map[string]any, projection agentvision.MessageProjection, err error) []map[string]any {
	if err != nil {
		panic(err)
	}
	next, err := agentvision.ApplyProjection(messages, projection, piVisionTranscriptHost())
	if err != nil {
		panic(err)
	}
	return next
}

func cloudAgentModelIntentSpecs(a cloudAgentModelIntentArgs) map[string]any {
	return mediaDecode[map[string]any](mediaflow.IntentSpecs(mediaflow.IntentArgs(a)))
}

func (s *Host) cloudAgentModelIntent(userID, canvasID, arguments string) (*logicalmodel.Intent, error) {
	intent, _, err := s.cloudAgentModelIntentWithSpecs(userID, canvasID, arguments)
	return intent, err
}

func (s *Host) cloudAgentModelIntentWithSpecs(userID, canvasID, arguments string) (*logicalmodel.Intent, cloudAgentModelIntentArgs, error) {
	if s == nil || s.AgentMedia == nil {
		return nil, cloudAgentModelIntentArgs{}, mediaflow.ErrUnavailable
	}
	raw, args, err := s.AgentMedia.ModelIntent(userID, canvasID, arguments)
	if err != nil || len(raw) == 0 {
		return nil, cloudAgentModelIntentArgs(args), err
	}
	var intent logicalmodel.Intent
	err = json.Unmarshal(raw, &intent)
	return &intent, cloudAgentModelIntentArgs(args), err
}

func (s *Host) cloudAgentModelIntentFromDocumentWithArgs(userID, projectID, arguments string, a cloudAgentModelIntentArgs, doc map[string]any) (*logicalmodel.Intent, error) {
	if s == nil || s.AgentMedia == nil {
		return nil, mediaflow.ErrUnavailable
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	raw, err = s.AgentMedia.ModelIntentDocument(userID, projectID, arguments, mediaflow.IntentArgs(a), raw)
	if err != nil {
		return nil, err
	}
	var intent logicalmodel.Intent
	err = json.Unmarshal(raw, &intent)
	return &intent, err
}

const (
	cloudAgentModelQueryDefaultLimit = 20
	cloudAgentModelQueryMaxLimit     = 50
	cloudAgentModelQueryMaxDetails   = 10
)

type cloudAgentModelView string

const (
	cloudAgentModelViewCandidates cloudAgentModelView = "candidates"
	cloudAgentModelViewExcluded   cloudAgentModelView = "excluded"
	cloudAgentModelViewDetails    cloudAgentModelView = "details"
)

type cloudAgentModelQueryOptions struct {
	View      cloudAgentModelView
	Offset    int
	Limit     int
	DetailIDs []string
}

func parseCloudAgentModelQueryOptions(view string, offset, limit int, detailIDs []string) (cloudAgentModelQueryOptions, error) {
	next, err := mediaflow.ParseQueryOptions(view, offset, limit, detailIDs)
	return cloudAgentModelQueryOptions{View: cloudAgentModelView(next.View), Offset: next.Offset, Limit: next.Limit, DetailIDs: next.DetailIDs}, err
}

func cloudAgentModelListDescription() string {
	return cloudAgentToolText("model_list")
}

func cloudAgentModelListSchema() map[string]any {
	str := cloudAgentToolStringSchema
	return map[string]any{
		"mode":               map[string]any{"type": "string", "enum": cloudAgentGenerationModeNames()},
		"referenceNodeIds":   map[string]any{"type": "array", "maxItems": 16, "items": str(cloudAgentToolText("parameter_045"))},
		"storyboardNodeId":   str("分镜表节点 ID；与 storyboardRowId 或 storyboardRowIds 同时传入，输入与时长从行读取"),
		"storyboardRowId":    str("单个分镜行 ID"),
		"storyboardRowIds":   map[string]any{"type": "array", "minItems": 1, "maxItems": 100, "uniqueItems": true, "items": map[string]any{"type": "string", "minLength": 1}},
		"size":               str("画幅或比例，与 generate_media 同名；视频必填，图片可选"),
		"quality":            str("生成质量档位；视频表示输出分辨率"),
		"imageResolution":    str("图片分辨率档位，与模型目录一致"),
		"imageParameters":    str("自定义图片参数 JSON 字符串，与 generate_media 相同口径"),
		"durationSeconds":    map[string]any{"type": "integer", "minimum": 0, "maximum": 60},
		"videoGenerateAudio": map[string]any{"type": "boolean"},
		"view":               map[string]any{"type": "string", "enum": []string{"candidates", "excluded", "details"}, "description": "默认 candidates"},
		"offset":             map[string]any{"type": "integer", "minimum": 0},
		"limit":              map[string]any{"type": "integer", "minimum": 1, "maximum": cloudAgentModelQueryMaxLimit},
		"detailSelectionIds": map[string]any{"type": "array", "minItems": 1, "maxItems": cloudAgentModelQueryMaxDetails, "uniqueItems": true, "items": str("model_list 返回的 selectionId")},
	}
}

func (s *Host) cloudAgentModelQuery(userID string, intent logicalmodel.Intent, requested map[string]any, options cloudAgentModelQueryOptions) (*cloudAgentModelQueryResult, error) {
	return s.cloudAgentModelQueryWithKnown(userID, intent, requested, nil, options)
}

func (s *Host) cloudAgentModelQueryWithKnown(userID string, intent logicalmodel.Intent, requested, known map[string]any, options cloudAgentModelQueryOptions) (*cloudAgentModelQueryResult, error) {
	if s == nil || s.AgentMedia == nil {
		return nil, mediaflow.ErrUnavailable
	}
	intentRaw, err := json.Marshal(intent)
	if err != nil {
		return nil, err
	}
	requestedRaw, err := json.Marshal(requested)
	if err != nil {
		return nil, err
	}
	knownRaw, err := json.Marshal(known)
	if err != nil {
		return nil, err
	}
	raw, err := s.AgentMedia.QueryModels(userID, intentRaw, requestedRaw, knownRaw, mediaflow.QueryOptions{View: string(options.View), Offset: options.Offset, Limit: options.Limit, DetailIDs: options.DetailIDs})
	if err != nil {
		return nil, err
	}
	var result cloudAgentModelQueryResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func cloudAgentGroupQuote(catalog *cloudAgentModelQueryResult, rowCount int) map[string]any {
	raw, err := json.Marshal(catalog)
	if err != nil {
		return nil
	}
	return cloudAgentLegacyGroupQuoteResult(mediaflow.GroupQuote(raw, rowCount))
}

type pinnedLogicalRoute = logicalmodel.PinnedRoute

// 批量生成：一次审批覆盖一组占位节点的收费生成。批准后由服务端执行器按并发提交、
// 逐条回写画布，阶段结束（试跑完成或全部结束）再把结果交回 Agent。
// 每次实际提交仍走 CreateTask 的完整准入：模型能力、参考归属、额度与报价都重新校验，
// 批次授权只放宽"每条都要用户点一次"，不放宽任何业务校验。
const (
	cloudAgentMediaBatchMaxItems      = 40
	cloudAgentMediaBatchMaxRetries    = 2
	cloudAgentMediaBatchStateLimit    = 200 << 10
	cloudAgentMediaBatchLeaseLifetime = 24 * time.Hour
	cloudAgentMediaBatchTaskLease     = 30 * time.Minute
	cloudAgentMediaBatchPollInterval  = time.Second
	cloudAgentMediaBatchDefaultSlots  = 3
)

const (
	cloudAgentMediaBatchPhaseApproval   = "approval"
	cloudAgentMediaBatchPhaseCanary     = "canary"
	cloudAgentMediaBatchPhaseCanaryDone = "canary_done"
	cloudAgentMediaBatchPhaseRunning    = "running"
	cloudAgentMediaBatchPhaseDone       = "done"
)

const (
	cloudAgentMediaBatchItemPending   = "pending"
	cloudAgentMediaBatchItemSubmitted = "submitted"
	cloudAgentMediaBatchItemSucceeded = "succeeded"
	cloudAgentMediaBatchItemFailed    = "failed"
	cloudAgentMediaBatchItemCancelled = "cancelled"
)

// cloudAgentPiMediaBatchPauseText 是批次在后台执行时交给运行时的占位结果；
// 批次结束后由真实回执替换（见 cloudAgentToolResultIsPlaceholder）。
const cloudAgentPiMediaBatchPauseText = "批次正在后台执行，完成后会把结果发给你。"

var errCloudAgentMediaBatchWait = mediaflow.ErrWait

type cloudAgentMediaBatch = mediaflow.Batch
type cloudAgentMediaBatchItem = mediaflow.BatchItem

func cloudAgentMediaBatchActive(state *cloudAgentRuntime) bool {
	return state != nil && state.MediaBatch.Active()
}

type cloudAgentMediaBatchArgs = canvasruntime.RunBatchArgs

func (s *Host) decodeCloudAgentBatchSelection(userID, raw string) (cloudAgentMediaBatchArgs, error) {
	args, err := mediaflow.DecodeBatchArgs(raw)
	args.ChannelModelID = ""
	if err != nil || !cloudAgentModelSelectionProvided(raw) {
		return args, err
	}
	input := cloudAgentMediaArgs{SelectionID: args.SelectionID, LogicalModelID: args.LogicalModelID, ChannelID: args.ChannelID, ChannelModelKey: args.ChannelModelKey}
	if err := s.validateCloudAgentModelSelection(userID, raw, &input); err != nil {
		return args, err
	}
	args.ChannelModelID, args.LogicalModelID, args.ChannelID, args.ChannelModelKey = input.ChannelModelID, input.LogicalModelID, input.ChannelID, input.ChannelModelKey
	return args, nil
}

var decodeCloudAgentMediaBatchArgs = mediaflow.DecodeBatchArgs

func cloudAgentMediaBatchItemArgs(doc map[string]any, args cloudAgentMediaBatchArgs, index int) (cloudAgentMediaArgs, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return cloudAgentMediaArgs{}, err
	}
	next, err := mediaflow.BatchItemArgs(raw, args, index)
	if err != nil {
		return cloudAgentMediaArgs{}, err
	}
	var result cloudAgentMediaArgs
	err = cloudAgentMediaAdoptDomainArgs(&result, next)
	return result, err
}
func cloudAgentMediaBatchItemCall(callID string, index int, args cloudAgentMediaArgs) (cloudAgentCall, error) {
	next, err := cloudAgentMediaDomainArgs(args)
	if err != nil {
		return cloudAgentCall{}, err
	}
	return mediaflow.BatchItemCall(callID, index, next)
}
func cloudAgentMediaBatchProbeState(state *cloudAgentRuntime) *cloudAgentRuntime {
	probe := *state
	probe.Approval = nil
	probe.AutoPreparedMedia = nil
	probe.AutoPreparedCallHash = ""
	return &probe
}

var cloudAgentCreditsLabel = mediaflow.CreditsLabel

type cloudAgentMediaBatchPrepared struct {
	plan  *cloudAgentMediaPlan
	item  cloudAgentMediaBatchItem
	model string
}

func (s *Host) closeCloudAgentMediaBatches() {
	s.mediaBatchMu.Lock()
	s.mediaBatchClosed = true
	for _, cancel := range s.mediaBatchWaiters {
		cancel()
	}
	s.mediaBatchMu.Unlock()
	s.mediaBatchWg.Wait()
}
