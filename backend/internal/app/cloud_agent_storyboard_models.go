package app

import (
	"encoding/json"
	"fmt"
	"strings"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/logicalmodel"
)

// cloudAgentQueryModels 是 model_list 的入口：单意图查询与分镜多行查询共用一套结果
// 合同与分页校验；多行查询只按真实行意图分组，不丢行也不吞掉行级问题。
func (s *Service) cloudAgentQueryModels(userID, canvasID, arguments string) (any, error) {
	var args cloudAgentModelIntentArgs
	if err := agenttool.DecodeJSONObject(arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	options, err := parseCloudAgentModelQueryOptions(args.View, args.Offset, args.Limit, args.DetailSelectionIDs)
	if err != nil {
		return nil, err
	}
	if args.StoryboardRowIDs == nil {
		intent, modelArgs, err := s.cloudAgentModelIntentWithSpecs(userID, canvasID, arguments)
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
		return s.cloudAgentModelQuery(userID, *intent, requested, options)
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
func (s *Service) cloudAgentQueryStoryboardModels(userID, canvasID string, args cloudAgentModelIntentArgs, options cloudAgentModelQueryOptions) (any, error) {
	if err := cloudAgentValidateStoryboardQuery(args, options); err != nil {
		return nil, err
	}
	canvas, _, doc, err := s.repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	requested := cloudAgentModelIntentSpecs(args)
	failedRows := 0
	groups := []map[string]any{}
	indexes := map[string]int{}
	rows := []any{}
	for _, rowID := range args.StoryboardRowIDs {
		intent, raw, resolveErr := s.cloudAgentStoryboardRowIntent(userID, canvas.ProjectID, args, rowID, doc)
		if resolveErr != nil {
			failedRows++
			rows = append(rows, map[string]any{"rowId": rowID, "issue": cloudAgentSafeToolError(resolveErr)})
			continue
		}
		key, keyErr := json.Marshal(intent)
		if keyErr != nil {
			return nil, keyErr
		}
		index, exists := indexes[string(key)]
		if !exists {
			catalog, listErr := s.cloudAgentModelQueryWithKnown(userID, *intent, requested, cloudAgentStoryboardKnownSpecs(intent), options)
			if listErr != nil {
				return nil, listErr
			}
			index = len(groups)
			indexes[string(key)] = index
			groups = append(groups, map[string]any{"group": index + 1, "rowCount": 0, "rowIds": []string{}, "catalog": catalog, "resolvedSpecs": cloudAgentStoryboardResolvedSpecs(intent)})
		}
		_ = raw
		group := groups[index]
		group["rowIds"] = append(group["rowIds"].([]string), rowID)
		group["rowCount"] = len(group["rowIds"].([]string))
		if catalog, ok := group["catalog"].(*cloudAgentModelQueryResult); ok {
			if quote := cloudAgentGroupQuote(catalog, group["rowCount"].(int)); quote != nil {
				group["quote"] = quote
			}
		}
		rows = append(rows, map[string]any{"rowId": rowID, "group": index + 1})
	}
	resolvedRows := len(args.StoryboardRowIDs) - failedRows
	for _, group := range groups {
		group["quoteStatus"] = cloudAgentStoryboardQuoteStatus(group["catalog"].(*cloudAgentModelQueryResult), options.View)
	}
	result := map[string]any{"groups": groups, "rows": rows, "totalRows": len(args.StoryboardRowIDs), "requestedRows": len(args.StoryboardRowIDs), "resolvedRows": resolvedRows, "failedRows": failedRows, "parsedComplete": failedRows == 0, "snapshotHash": cloudAgentCanvasHash(doc), "storyboardNodeId": args.StoryboardNodeID}
	return result, nil
}

func (s *Service) cloudAgentStoryboardRowIntent(userID, projectID string, args cloudAgentModelIntentArgs, rowID string, doc map[string]any) (*logicalmodel.Intent, string, error) {
	rowArgs := args
	rowArgs.StoryboardRowIDs = nil
	rowArgs.StoryboardRowID = rowID
	rowArgs.View, rowArgs.Offset, rowArgs.Limit, rowArgs.DetailSelectionIDs = "", 0, 0, nil
	rowArgs.DurationSeconds = 0
	rowArgs.VideoGenerateAudio = args.VideoGenerateAudio
	raw := cloudAgentStoryboardRowArguments(rowArgs, rowID)
	intent, err := s.cloudAgentModelIntentFromDocumentWithArgs(userID, projectID, string(raw), rowArgs, doc)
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
	if args.StoryboardNodeID == "" || args.StoryboardRowID != "" || args.ReferenceNodeIDs != nil || (args.Mode != "image" && args.Mode != "video") {
		return cloudAgentFieldError("storyboardNodeId", "invalid_value", "多镜头查询需要分镜表、行 ID 列表及 image/video 模式，不能另传单行或引用")
	}
	if options.View == cloudAgentModelViewDetails {
		return cloudAgentFieldError("view", "mutually_exclusive", "分镜多行查询不支持详情视图；请按单行或句柄查询")
	}
	if len(args.StoryboardRowIDs) < 1 || len(args.StoryboardRowIDs) > 100 {
		return cloudAgentFieldError("storyboardRowIds", "item_count", "请选择1到100个分镜行")
	}
	seen := map[string]bool{}
	for _, id := range args.StoryboardRowIDs {
		if id == "" || seen[id] {
			return cloudAgentFieldError("storyboardRowIds", "invalid_value", "分镜行 ID 不能为空或重复")
		}
		seen[id] = true
	}
	return nil
}
