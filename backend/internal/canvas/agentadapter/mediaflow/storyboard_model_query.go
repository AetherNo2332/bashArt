package mediaflow

import (
	"encoding/json"
	"fmt"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/logicalmodel"
)

func (r *Runtime) QueryCanvasModels(userID, canvasID, arguments string) (json.RawMessage, error) {
	if r == nil || missing(r.deps.Documents) || missing(r.deps.Models) {
		return nil, ErrUnavailable
	}
	result, err := r.queryCanvasModels(userID, canvasID, arguments)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}
func (r *Runtime) modelIntentTyped(userID, canvasID, arguments string) (*logicalmodel.Intent, IntentArgs, error) {
	raw, args, err := r.ModelIntent(userID, canvasID, arguments)
	if err != nil || len(raw) == 0 {
		return nil, args, err
	}
	var intent logicalmodel.Intent
	err = json.Unmarshal(raw, &intent)
	return &intent, args, err
}
func (r *Runtime) modelIntentDocumentTyped(userID, projectID, arguments string, args IntentArgs, doc map[string]any) (*logicalmodel.Intent, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	raw, err = r.ModelIntentDocument(userID, projectID, arguments, args, raw)
	if err != nil {
		return nil, err
	}
	var intent logicalmodel.Intent
	err = json.Unmarshal(raw, &intent)
	return &intent, err
}

// cloudAgentQueryModels 是 model_list 的入口：单意图查询与分镜多行查询共用一套结果
// 合同与分页校验；多行查询只按真实行意图分组，不丢行也不吞掉行级问题。
func (s *Runtime) queryCanvasModels(userID, canvasID, arguments string) (any, error) {
	var args cloudAgentModelIntentArgs
	if err := agenttool.DecodeJSONObject(arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	options, err := parseCloudAgentModelQueryOptions(args.View, args.Offset, args.Limit, args.DetailSelectionIDs)
	if err != nil {
		return nil, err
	}
	if args.StoryboardRowIDs == nil {
		intent, modelArgs, err := s.modelIntentTyped(userID, canvasID, arguments)
		if err != nil {
			return nil, err
		}
		if intent == nil {
			return nil, cloudAgentModelQueryRequired("mode", "请指定生成模式后再查询模型")
		}
		requested := cloudAgentModelIntentSpecs(modelArgs)
		if args.StoryboardRowID != "" {
			return s.cloudAgentModelQueryWithKnown(userID, *intent, requested, cloudAgentStoryboardKnownSpecs(intent), options)
		}
		return s.cloudAgentModelQueryWithKnown(userID, *intent, requested, nil, options)
	}
	var rawFields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(arguments), &rawFields); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	if _, exists := rawFields["durationSeconds"]; exists {
		return nil, cloudAgentFieldError("durationSeconds", "mutually_exclusive", "分镜行时长由行内容决定；多行查询请移除 durationSeconds，单行查询也按行时长核价")
	}
	return s.cloudAgentQueryStoryboardModels(userID, canvasID, args, options)
}

// cloudAgentQueryStoryboardModels 把每一行解析成真实意图后分组；相同意图共用一份
// 候选目录，行级错误单独返回，不隐藏整行的失败。
type cloudAgentStoryboardModelReader struct {
	service           *Runtime
	userID, projectID string
	args              cloudAgentModelIntentArgs
	options           cloudAgentModelQueryOptions
	document          map[string]any
	catalogs          map[string]*cloudAgentModelQueryResult
}

func (h *cloudAgentStoryboardModelReader) RowIntent(rowID string) (runops.StoryboardRowIntent, error) {
	intent, _, err := h.service.cloudAgentStoryboardRowIntent(h.userID, h.projectID, h.args, rowID, h.document)
	if err != nil {
		return runops.StoryboardRowIntent{}, err
	}
	identity, err := json.Marshal(intent)
	if err != nil {
		return runops.StoryboardRowIntent{}, err
	}
	specs, err := json.Marshal(cloudAgentStoryboardResolvedSpecs(intent))
	return runops.StoryboardRowIntent{Identity: identity, ResolvedSpecs: specs}, err
}
func (h *cloudAgentStoryboardModelReader) Catalog(row runops.StoryboardRowIntent) (runops.StoryboardCatalog, error) {
	var intent logicalmodel.Intent
	if err := json.Unmarshal(row.Identity, &intent); err != nil {
		return runops.StoryboardCatalog{}, err
	}
	catalog, err := h.service.cloudAgentModelQueryWithKnown(h.userID, intent, cloudAgentModelIntentSpecs(h.args), cloudAgentStoryboardKnownSpecs(&intent), h.options)
	if err != nil {
		return runops.StoryboardCatalog{}, err
	}
	raw, err := json.Marshal(catalog)
	if err != nil {
		return runops.StoryboardCatalog{}, err
	}
	h.catalogs[string(raw)] = catalog
	facts := runops.StoryboardCatalog{Document: raw, Status: catalog.Status, ModelCount: len(catalog.Models), Quotes: []runops.StoryboardModelQuote{}}
	for _, model := range catalog.Models {
		quote := runops.StoryboardModelQuote{SelectionID: model.SelectionID}
		if model.Quote != nil {
			quote.Available = model.Quote.Status == "available"
			quote.AmountMicrocredits = model.Quote.AmountMicrocredits
			quote.Estimated = model.Quote.Estimated
		}
		facts.Quotes = append(facts.Quotes, quote)
	}
	return facts, nil
}
func storyboardModelRequest(args cloudAgentModelIntentArgs, options cloudAgentModelQueryOptions) runops.StoryboardModelRequest {
	return runops.StoryboardModelRequest{Mode: args.Mode, NodeID: args.StoryboardNodeID, SingleRowID: args.StoryboardRowID, RowIDs: args.StoryboardRowIDs, ReferenceNodeIDs: args.ReferenceNodeIDs, View: string(options.View)}
}
func (s *Runtime) cloudAgentQueryStoryboardModels(userID, canvasID string, args cloudAgentModelIntentArgs, options cloudAgentModelQueryOptions) (any, error) {
	request := storyboardModelRequest(args, options)
	if err := runops.ValidateStoryboardModelQuery(request); err != nil {
		return nil, err
	}
	canvas, err := s.deps.Documents.ReadDocument(userID, canvasID)
	var doc map[string]any
	if err == nil {
		err = json.Unmarshal(canvas.Raw, &doc)
	}
	if err != nil {
		return nil, err
	}
	reader := &cloudAgentStoryboardModelReader{service: s, userID: userID, projectID: canvas.ProjectID, args: args, options: options, document: doc, catalogs: map[string]*cloudAgentModelQueryResult{}}
	result, err := runops.QueryStoryboardModels(reader, request, cloudAgentCanvasHash(doc))
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	// Preserve the existing in-process result shape while the domain boundary is Raw.
	var out map[string]any
	if err = json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	groups := make([]map[string]any, 0, len(result.Groups))
	for _, item := range result.Groups {
		var group map[string]any
		body, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(body, &group); err != nil {
			return nil, err
		}
		group["group"], group["rowCount"], group["rowIds"], group["catalog"] = item.Group, item.RowCount, item.RowIDs, reader.catalogs[string(item.Catalog)]
		groups = append(groups, group)
	}
	rows := make([]any, 0, len(result.Rows))
	for _, item := range result.Rows {
		row := map[string]any{"rowId": item.RowID}
		if item.Issue != "" {
			row["issue"] = item.Issue
		} else {
			row["group"] = item.Group
		}
		rows = append(rows, row)
	}
	out["groups"], out["rows"] = groups, rows
	out["totalRows"], out["requestedRows"], out["resolvedRows"], out["failedRows"] = result.TotalRows, result.RequestedRows, result.ResolvedRows, result.FailedRows
	return out, nil
}

func (s *Runtime) cloudAgentStoryboardRowIntent(userID, projectID string, args cloudAgentModelIntentArgs, rowID string, doc map[string]any) (*logicalmodel.Intent, string, error) {
	rowArgs := args
	rowArgs.StoryboardRowIDs = nil
	rowArgs.StoryboardRowID = rowID
	rowArgs.View, rowArgs.Offset, rowArgs.Limit, rowArgs.DetailSelectionIDs = "", 0, 0, nil
	rowArgs.DurationSeconds = 0
	rowArgs.VideoGenerateAudio = args.VideoGenerateAudio
	raw := cloudAgentStoryboardRowArguments(rowArgs, rowID)
	intent, err := s.modelIntentDocumentTyped(userID, projectID, string(raw), rowArgs, doc)
	if err != nil {
		return nil, "", fmt.Errorf("%w", err)
	}
	return intent, string(raw), nil
}

// cloudAgentStoryboardRowArguments 构造内部合法的公开投影：分镜输入由行决定，
// 不能把带 null/0 的全量领域结构序列化后送进外部存在性校验。
func cloudAgentStoryboardRowArguments(args cloudAgentModelIntentArgs, rowID string) []byte {
	fields := map[string]any{"mode": args.Mode, "storyboardNodeId": args.StoryboardNodeID, "storyboardRowId": rowID}
	if value := strings.TrimSpace(args.Size); value != "" {
		fields["size"] = value
	}
	if value := strings.TrimSpace(args.Quality); value != "" {
		fields["quality"] = value
	}
	if value := strings.TrimSpace(args.ImageResolution); value != "" {
		fields["imageResolution"] = value
	}
	if value := strings.TrimSpace(args.ImageParameters); value != "" {
		fields["imageParameters"] = value
	}
	if args.VideoGenerateAudio != nil {
		fields["videoGenerateAudio"] = *args.VideoGenerateAudio
	}
	raw, _ := json.Marshal(fields)
	return raw
}

// cloudAgentStoryboardResolvedSpecs 记录该组由分镜行内容解析出的规格（行时长属于行事实，
// 不进入模型默认字段）；组内行共享同一意图。
func cloudAgentStoryboardResolvedSpecs(intent *logicalmodel.Intent) map[string]any {
	specs := map[string]any{}
	if intent != nil {
		if seconds, ok := modelSpecInt(intent.Options["videoSeconds"]); ok && seconds > 0 {
			specs["durationSeconds"] = seconds
		}
	}
	return specs
}

// cloudAgentStoryboardQuoteStatus 把行解析覆盖与报价覆盖分开：组解析成功但没有可报价
// 候选、当前视图不返回报价、当前页为空各有独立原因，不能一律说 complete。
func cloudAgentStoryboardQuoteStatus(catalog *cloudAgentModelQueryResult, view cloudAgentModelView) string {
	switch {
	case catalog == nil:
		return "unavailable"
	case catalog.Status == "no_match":
		return "no_match"
	case view != cloudAgentModelViewCandidates:
		return "view_without_quotes"
	case len(catalog.Models) == 0:
		return "empty_page"
	default:
		return "priced"
	}
}

func cloudAgentStoryboardKnownSpecs(intent *logicalmodel.Intent) map[string]any {
	known := map[string]any{}
	if intent != nil {
		if seconds, ok := modelSpecInt(intent.Options["videoSeconds"]); ok && seconds > 0 {
			known["durationSeconds"] = seconds
		}
	}
	return known
}

// cloudAgentValidateStoryboardQuery 校验多行查询的形态与行 ID 集合，保持主流程只做编排。
func cloudAgentValidateStoryboardQuery(args cloudAgentModelIntentArgs, options cloudAgentModelQueryOptions) error {
	return runops.ValidateStoryboardModelQuery(storyboardModelRequest(args, options))
}
