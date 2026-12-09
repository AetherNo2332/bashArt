package app

import (
	"encoding/json"
	"strings"
	"time"
	agentmodelview "yingce/backend/internal/agent/modelview"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"

	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/model"
)

func (s *Service) piModelStepImageReferences(run *model.CloudAgentExecution, state *cloudAgentRuntime, canonical *canonicalAgentRequest) ([]providerMedia, error) {
	if state.VisionRequestTail {
		return s.piProjectVisionTail(run, state, canonical)
	}
	return s.piLegacyModelStepImageReferences(run, state, canonical)
}

func (s *Service) piLegacyModelStepImageReferences(run *model.CloudAgentExecution, state *cloudAgentRuntime, canonical *canonicalAgentRequest) ([]providerMedia, error) {
	keys := cloudAgentCanonicalImageKeys(canonical)
	if len(keys) == 0 {
		return nil, nil
	}
	var authorized map[string]bool
	if state.Context != nil {
		scope := agentBusinessScope(state.Request)
		var err error
		authorized, err = s.agentScopedImageKeys(run.UserID, scope)
		if err != nil {
			return nil, err
		}
		if scope.Type == "canvas" && run.ParentID != "" && piHasUnboundImage(keys, authorized) {
			historical, err := s.piHistoricalCanvasImages(run)
			if err != nil {
				return nil, err
			}
			*canonical = projectUnboundPiHistoricalImages(*canonical, historical, authorized)
		}
	}
	budget := state.VisionBatchBudget
	if budget.MaxImages == 0 && budget.MaxCost == 0 {
		if configured, err := s.cloudAgentVisionBatchBudget(state.Request); err == nil {
			budget = configured
		}
	}
	*canonical, _ = projectCloudAgentVisionRequest(*canonical, budget, state.DeliveredImageSHAs, state.DeliveredImageComparisons)
	return s.cloudAgentAuthorizedImageReferences(run.UserID, state.Request, canonical, authorized)
}

func piHasUnboundImage(keys []string, authorized map[string]bool) bool {
	return pi.HasUnboundImage(keys, authorized)
}

type piHistoricalImage struct {
	key     string
	caption string
}

func piHistoryImageAt(parts []any, index int) piHistoricalImage {
	part, _ := parts[index].(map[string]any)
	if index == 0 || stringValue(part["type"]) != "image_url" {
		return piHistoricalImage{}
	}
	image, _ := part["image_url"].(map[string]any)
	key := stringValue(image["url"])
	captionPart, _ := parts[index-1].(map[string]any)
	caption := stringValue(captionPart["text"])
	if !strings.HasPrefix(key, "resource:") || stringValue(captionPart["type"]) != "text" ||
		stringValue(cloudAgentImageReceipt(caption)["nodeId"]) == "" {
		return piHistoricalImage{}
	}
	return piHistoricalImage{key: key, caption: caption}
}

func (s *Service) piHistoricalCanvasImages(run *model.CloudAgentExecution) (map[piHistoricalImage]bool, error) {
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
	historical := map[piHistoricalImage]bool{}
	for _, entry := range branch {
		if entry.Type != "message" || !strings.Contains(string(entry.Message), "image_url") {
			continue
		}
		var message struct {
			Role          string `json:"role"`
			CanvasContent []any  `json:"canvasContent"`
		}
		if err := json.Unmarshal(entry.Message, &message); err != nil {
			return nil, err
		}
		if message.Role != "user" {
			continue
		}
		for index := range message.CanvasContent {
			if image := piHistoryImageAt(message.CanvasContent, index); image.key != "" {
				historical[image] = owners[entry.ID] != "" && owners[entry.ID] != run.ID
			}
		}
	}
	return historical, nil
}

func projectUnboundPiHistoricalImages(canonical canonicalAgentRequest, historical map[piHistoricalImage]bool, authorized map[string]bool) canonicalAgentRequest {
	canonical.Messages = append([]map[string]any(nil), canonical.Messages...)
	for messageIndex, message := range canonical.Messages {
		parts, _ := message["content"].([]any)
		if stringValue(message["role"]) != "user" || len(parts) == 0 {
			continue
		}
		var projected []any
		for index := range parts {
			image := piHistoryImageAt(parts, index)
			if !historical[image] || authorized[image.key] {
				continue
			}
			if projected == nil {
				projected = append([]any(nil), parts...)
			}
			projected[index] = map[string]any{"type": "text", "text": "这张历史图片已不再绑定于当前画布，未发送原图；需要图片时请重新读取当前节点。"}
		}
		if projected != nil {
			copy := cloneStringAnyMap(message)
			copy["content"] = projected
			canonical.Messages[messageIndex] = copy
		}
	}
	return canonical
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

func cloudAgentModelIntentSpecs(a cloudAgentModelIntentArgs) map[string]any {
	specs := map[string]any{}
	if value := strings.TrimSpace(a.Size); value != "" {
		specs["size"] = value
	}
	if value := strings.TrimSpace(a.Quality); value != "" {
		specs["quality"] = value
	}
	if value := strings.TrimSpace(a.ImageResolution); value != "" {
		specs["imageResolution"] = value
	}
	if value := strings.TrimSpace(a.ImageParameters); value != "" {
		specs["imageParameters"] = value
	}
	if a.DurationSeconds > 0 {
		specs["durationSeconds"] = a.DurationSeconds
	}
	if a.VideoGenerateAudio != nil {
		specs["videoGenerateAudio"] = *a.VideoGenerateAudio
	}
	return specs
}

func (s *Service) cloudAgentModelIntent(userID, canvasID, arguments string) (*logicalmodel.Intent, error) {
	intent, _, err := s.cloudAgentModelIntentWithSpecs(userID, canvasID, arguments)
	return intent, err
}

func (s *Service) cloudAgentModelIntentWithSpecs(userID, canvasID, arguments string) (*logicalmodel.Intent, cloudAgentModelIntentArgs, error) {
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

func (s *Service) cloudAgentModelIntentFromDocumentWithArgs(userID, projectID, arguments string, a cloudAgentModelIntentArgs, doc map[string]any) (*logicalmodel.Intent, error) {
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

func (s *Service) cloudAgentModelQuery(userID string, intent logicalmodel.Intent, requested map[string]any, options cloudAgentModelQueryOptions) (*cloudAgentModelQueryResult, error) {
	return s.cloudAgentModelQueryWithKnown(userID, intent, requested, nil, options)
}

func (s *Service) cloudAgentModelQueryWithKnown(userID string, intent logicalmodel.Intent, requested, known map[string]any, options cloudAgentModelQueryOptions) (*cloudAgentModelQueryResult, error) {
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
	if catalog == nil || rowCount <= 0 || len(catalog.Models) == 0 {
		return nil
	}
	quotes := []map[string]any{}
	complete := true
	for _, model := range catalog.Models {
		if model.Quote == nil || model.Quote.Status != "available" {
			complete = false
			continue
		}
		quotes = append(quotes, map[string]any{
			"selectionId": model.SelectionID, "rowCount": rowCount,
			"amountMicrocredits": model.Quote.AmountMicrocredits * int64(rowCount), "estimated": model.Quote.Estimated,
		})
	}
	if len(quotes) == 0 {
		return nil
	}
	return map[string]any{"rowCount": rowCount, "complete": complete, "quotes": quotes}
}

type cloudAgentModelQueryResult struct {
	Status          string                        `json:"status"`
	ResolvedIntent  cloudAgentResolvedIntent      `json:"resolvedIntent"`
	Models          []cloudAgentModelCandidate    `json:"models"`
	Page            *cloudAgentModelPage          `json:"page,omitempty"`
	ExcludedSummary []cloudAgentModelExclusionSum `json:"excludedSummary"`
	ExcludedModels  []cloudAgentModelExclusion    `json:"excludedModels,omitempty"`
}

type cloudAgentResolvedIntent struct {
	Mode           string         `json:"mode"`
	RequestedSpecs map[string]any `json:"requestedSpecs"`
}

type cloudAgentModelPage struct {
	Offset     int  `json:"offset"`
	Limit      int  `json:"limit"`
	Total      int  `json:"total"`
	HasMore    bool `json:"hasMore"`
	NextOffset *int `json:"nextOffset,omitempty"`
}

type cloudAgentModelCandidate struct {
	SelectionID     string                  `json:"selectionId"`
	DisplayName     string                  `json:"displayName"`
	RouteLabel      string                  `json:"routeLabel"`
	Capability      string                  `json:"capability"`
	Tags            []model.ChannelModelTag `json:"tags"`
	Description     string                  `json:"description"`
	EffectiveSpecs  map[string]any          `json:"effectiveSpecs"`
	DefaultedFields []string                `json:"defaultedFields"`
	Quote           *cloudAgentModelQuote   `json:"quote"`
	Details         *cloudAgentModelDetail  `json:"details,omitempty"`
}

type cloudAgentModelQuote struct {
	Status             string                            `json:"status"`
	Basis              string                            `json:"basis"`
	Estimated          bool                              `json:"estimated"`
	BillingMode        string                            `json:"billingMode"`
	Quantity           int64                             `json:"quantity"`
	AmountMicrocredits int64                             `json:"amountMicrocredits"`
	ReferenceVideo     *logicalmodel.QuoteReferenceVideo `json:"referenceVideo,omitempty"`
}

type cloudAgentModelDetail struct {
	ParameterContract     string           `json:"parameterContract,omitempty"`
	ParameterContractNote string           `json:"parameterContractNote,omitempty"`
	SubmittableFields     []string         `json:"submittableFields"`
	InputConstraints      any              `json:"inputConstraints,omitempty"`
	OptionConstraints     any              `json:"optionConstraints,omitempty"`
	ImageSize             any              `json:"imageSize,omitempty"`
	ImageParameters       any              `json:"imageParameters,omitempty"`
	BillableCombinations  []map[string]any `json:"billableCombinations,omitempty"`
}

type cloudAgentModelExclusionSum struct {
	Kind  string `json:"kind"`
	Field string `json:"field,omitempty"`
	Count int    `json:"count"`
}

type cloudAgentModelExclusion struct {
	DisplayName string                           `json:"displayName"`
	RouteLabel  string                           `json:"routeLabel"`
	Reasons     []cloudAgentModelExclusionReason `json:"reasons"`
}

type cloudAgentModelExclusionReason struct {
	Kind    string `json:"kind"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

func cloudAgentModelScalar(value any) agentmodelview.Scalar {
	switch typed := value.(type) {
	case int:
		return agentmodelview.Scalar{Kind: "int", Int: typed}
	case int64:
		return agentmodelview.Scalar{Kind: "int64", Int64: typed}
	case float64:
		return agentmodelview.Scalar{Kind: "float64", Float64: typed}
	case json.Number:
		return agentmodelview.Scalar{Kind: "number", Text: string(typed)}
	case string:
		return agentmodelview.Scalar{Kind: "string", Text: typed}
	case bool:
		return agentmodelview.Scalar{Kind: "bool", Bool: typed}
	default:
		return agentmodelview.Scalar{}
	}
}

func modelSpecInt(value any) (int, bool) { return agentmodelview.SpecInt(cloudAgentModelScalar(value)) }

func modelSpecBool(value any) (bool, bool) {
	return agentmodelview.SpecBool(cloudAgentModelScalar(value))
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

type cloudAgentMediaBatch struct {
	ID              string                     `json:"id"`
	CallID          string                     `json:"callId"`
	Mode            string                     `json:"mode"`
	ModelName       string                     `json:"modelName,omitempty"`
	Phase           string                     `json:"phase"`
	Concurrency     int                        `json:"concurrency"`
	Canary          bool                       `json:"canary,omitempty"`
	MaxRetries      int                        `json:"maxRetries"`
	CapMicrocredits int64                      `json:"capMicrocredits"`
	Items           []cloudAgentMediaBatchItem `json:"items"`
}

type cloudAgentMediaBatchItem struct {
	NodeID          string              `json:"nodeId"`
	Title           string              `json:"title,omitempty"`
	Arguments       string              `json:"arguments"`
	ResolvedHash    string              `json:"resolvedHash"`
	SpecHash        string              `json:"specHash"`
	Amount          int64               `json:"amountMicrocredits"`
	Duration        int                 `json:"durationSeconds,omitempty"`
	PinnedRoute     *pinnedLogicalRoute `json:"pinnedRoute,omitempty"`
	ResourceIDs     []string            `json:"resourceIds,omitempty"`
	Status          string              `json:"status"`
	TaskIDs         []string            `json:"taskIds,omitempty"`
	Attempts        int                 `json:"attempts,omitempty"`
	PromptChanged   bool                `json:"promptChanged,omitempty"`
	PreviousNodeIDs []string            `json:"previousNodeIds,omitempty"`
	Error           string              `json:"error,omitempty"`
}

func (b *cloudAgentMediaBatch) active() bool         { return b != nil && mediaflow.BatchActive(b.Phase) }
func (item cloudAgentMediaBatchItem) taskID() string { return mediaflow.LastTaskID(item.TaskIDs) }
func cloudAgentMediaBatchActive(state *cloudAgentRuntime) bool {
	return state != nil && state.MediaBatch.active()
}
func (b *cloudAgentMediaBatch) inFlight() int {
	if b == nil {
		return 0
	}
	statuses := make([]string, 0, len(b.Items))
	for _, item := range b.Items {
		statuses = append(statuses, item.Status)
	}
	return mediaflow.BatchInFlight(statuses)
}

type cloudAgentMediaBatchArgs = canvasruntime.RunBatchArgs

func (s *Service) decodeCloudAgentBatchSelection(userID, raw string) (cloudAgentMediaBatchArgs, error) {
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

func (s *Service) closeCloudAgentMediaBatches() {
	s.mediaBatchMu.Lock()
	s.mediaBatchClosed = true
	for _, cancel := range s.mediaBatchWaiters {
		cancel()
	}
	s.mediaBatchMu.Unlock()
	s.mediaBatchWg.Wait()
}
