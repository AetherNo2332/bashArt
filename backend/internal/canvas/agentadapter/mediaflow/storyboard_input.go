package mediaflow

import (
	"encoding/json"
	"strconv"
	agenttool "yingce/backend/internal/agent/tool"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/references"
	tasks "yingce/backend/internal/task/canvasbinding"
)

type StoryboardInputPort interface {
	StoryboardProject(userID, canvasID string) (string, error)
	Reference(userID, projectID string, node json.RawMessage) (json.RawMessage, string, error)
}
func storyboardInputRaw(value any) json.RawMessage { raw, _ := json.Marshal(value); return raw }
func storyboardInputReference(port StoryboardInputPort, userID, projectID string, node map[string]any) (map[string]any, string, error) {
	raw, field, err := port.Reference(userID, projectID, storyboardInputRaw(node))
	if err != nil {
		return nil, field, err
	}
	value, err := object(raw)
	return value, field, err
}
func PrepareStoryboardInput(port StoryboardInputPort, userID, canvasID string, document, request json.RawMessage) (json.RawMessage, error) {
	var req tasks.SubmitRequest
	if err := json.Unmarshal(request, &req); err != nil {
		return nil, err
	}
	result, err := prepareStoryboardInput(port, userID, canvasID, document, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}
func prepareStoryboardInput(port StoryboardInputPort, userID, canvasID string, document json.RawMessage, req tasks.SubmitRequest) (tasks.TaskRequest, error) {
	if missing(port) {
		return req.Task, ErrUnavailable
	}
	doc, err := object(document)
	if err != nil {
		return req.Task, err
	}
	if !references.Enabled(doc) {
		return req.Task, cloudAgentFieldError("storyboardNodeId", "reference_migration_required", "请先在画布中规范化历史引用")
	}
	call := Call{}
	call.Function.Arguments = "{}"
	a, err := ResolveStoryboardArguments(document, call, Args{Mode: req.Task.Mode, StoryboardNodeID: req.TargetNodeID, StoryboardRowID: req.Consumer.RowID, NodeID: req.Consumer.OutputNodeID})
	if err != nil {
		return req.Task, err
	}
	projectID, err := port.StoryboardProject(userID, canvasID)
	if err != nil {
		return req.Task, err
	}
	nodes := map[string]map[string]any{}
	for _, n := range objects(doc["nodes"]) {
		nodes[text(n["id"])] = n
	}
	refs := map[string]any{}
	for _, id := range a.ReferenceNodeIDs {
		ref, field, err := storyboardInputReference(port, userID, projectID, nodes[id])
		if err != nil {
			return req.Task, err
		}
		list, _ := refs[field].([]any)
		refs[field] = append(list, ref)
	}
	if err = validateCloudAgentMediaReferences(a.Mode, refs); err != nil {
		return req.Task, err
	}
	prompt, err := ComposeStoryboardPrompt(a.Prompt, storyboardInputRaw(a.ResolvedBindings), storyboardInputRaw(refs))
	if err != nil {
		return req.Task, err
	}
	prompt, err = agenttool.MediaReferencePrompt(prompt, promptReferences(refs))
	if err != nil {
		return req.Task, err
	}
	config := map[string]any{}
	if original, ok := req.Task.Input["config"].(map[string]any); ok {
		for k, v := range original {
			config[k] = v
		}
	}
	if a.Mode == "video" {
		config["videoSeconds"] = strconv.Itoa(a.Duration)
	}
	metadata := map[string]any{"storyboardNodeId": a.StoryboardNodeID, "storyboardRowId": a.StoryboardRowID}
	metaRaw, refsRaw, err := canvasapp.ApplyStoryboardBindingMetadataRaw(storyboardInputRaw(metadata), storyboardInputRaw(refs), a.ResolvedBindings)
	if err != nil {
		return req.Task, err
	}
	metadata, err = object(metaRaw)
	if err != nil {
		return req.Task, err
	}
	refs, err = object(refsRaw)
	if err != nil {
		return req.Task, err
	}
	refs["mode"], refs["prompt"], refs["config"], refs["metadata"] = a.Mode, prompt, config, metadata
	resolved := req.Task
	resolved.Input = refs
	resolved.Prompt = prompt
	resolved.Operation = cloudAgentMediaOperation(a.Mode, refs)
	if a.Mode == "video" {
		metadata["videoEditOperation"] = resolved.Operation
	}
	return resolved, nil
}

