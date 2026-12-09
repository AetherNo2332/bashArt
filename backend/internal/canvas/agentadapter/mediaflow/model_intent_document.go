package mediaflow

import (
	"encoding/json"
	"strconv"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
)

func (r *Runtime) ModelIntent(userID, canvasID, arguments string) (json.RawMessage, IntentArgs, error) {
	var args IntentArgs
	if r == nil {
		return nil, args, ErrUnavailable
	}
	if err := agenttool.DecodeJSONObject(arguments, &args); err != nil {
		return nil, args, cloudAgentJSONArgumentError(err)
	}
	if args.Mode == "" && len(args.ReferenceNodeIDs) == 0 && args.StoryboardNodeID == "" && args.StoryboardRowID == "" {
		return nil, args, nil
	}
	if err := validateCloudAgentModelIntentArgs(args); err != nil {
		return nil, args, err
	}
	document, err := r.deps.Documents.ReadDocument(userID, canvasID)
	if err != nil {
		return nil, args, err
	}
	raw, err := r.ModelIntentDocument(userID, document.ProjectID, arguments, args, document.Raw)
	return raw, args, err
}
func (r *Runtime) ModelIntentDocument(userID, projectID, arguments string, args IntentArgs, document json.RawMessage) (json.RawMessage, error) {
	if r == nil {
		return nil, ErrUnavailable
	}
	doc, err := object(document)
	if err != nil {
		return nil, err
	}
	intent, err := r.modelIntentFromDocument(userID, projectID, arguments, args, doc)
	if err != nil {
		return nil, err
	}
	return json.Marshal(intent)
}
func resolveIntentStoryboard(doc map[string]any, arguments, mode, boardID, rowID string) ([]string, int, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, 0, err
	}
	call := Call{}
	call.Function.Arguments = arguments
	args, err := ResolveStoryboardArguments(raw, call, Args{Mode: mode, StoryboardNodeID: boardID, StoryboardRowID: rowID})
	return args.ReferenceNodeIDs, args.Duration, err
}
func (r *Runtime) modelIntentFromDocument(userID, projectID, arguments string, a IntentArgs, doc map[string]any) (*logicalmodel.Intent, error) {
	rowDuration := 0
	if a.StoryboardNodeID != "" {
		referenceNodeIDs, duration, err := resolveIntentStoryboard(doc, arguments, a.Mode, a.StoryboardNodeID, a.StoryboardRowID)
		if err != nil {
			return nil, err
		}
		if duration > 0 && a.DurationSeconds > 0 && a.DurationSeconds != duration {
			return nil, cloudAgentFieldError("durationSeconds", "mutually_exclusive", "显式时长与分镜行时长不一致；请省略 durationSeconds 以使用行时长，或先修改分镜行")
		}
		a.ReferenceNodeIDs = referenceNodeIDs
		rowDuration = duration
	}
	refs, err := r.collectIntentReferences(userID, projectID, doc, a.ReferenceNodeIDs)
	if err != nil {
		return nil, err
	}
	if err := validateCloudAgentMediaReferences(a.Mode, refs); err != nil {
		return nil, err
	}
	refs["mode"] = a.Mode
	if config := cloudAgentModelIntentConfig(a, rowDuration); config != nil {
		refs["config"] = config
	}
	operation := cloudAgentMediaOperation(a.Mode, refs)
	if a.Mode == "video" {
		operation = ""
	}
	intent := logicalmodel.IntentFromTaskInput(refs, "canvas_"+a.Mode, operation)
	// 路由意图只统计输入数；查询报价还需保留资源库已知时长。
	// 任一时长未知时沿用报价的 estimated 合同，真实提交仍以后端实测为准。
	if videos, ok := refs["referenceVideos"].([]any); ok {
		durations := make([]int64, 0, len(videos))
		for _, raw := range videos {
			video, _ := raw.(map[string]any)
			duration, err := strconv.ParseInt(stringValue(video["durationMs"]), 10, 64)
			if err != nil || duration <= 0 {
				durations = nil
				break
			}
			durations = append(durations, duration)
		}
		intent.ReferenceVideoDurationsMs = durations
	}
	return &intent, nil
}

func (r *Runtime) collectIntentReferences(userID, projectID string, doc map[string]any, referenceNodeIDs []string) (map[string]any, error) {
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return nil, err
	}
	refs := map[string]any{}
	seen := map[string]bool{}
	for _, id := range referenceNodeIDs {
		if id == "" || seen[id] || nodes[id] == nil {
			return nil, kernel.BadAuthRequest("参考节点不存在或重复")
		}
		seen[id] = true
		ref, field, err := r.reference(userID, projectID, nodes[id])
		if err != nil {
			return nil, err
		}
		list, _ := refs[field].([]any)
		refs[field] = append(list, ref)
	}
	return refs, nil
}
