package runops

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/repository"
)

func ReadStoryboardTool(adapter *storyboardagent.Adapter, repo *repository.Repository, userID, canvasID string, call canvasruntime.Call) (json.RawMessage, error) {
	if adapter == nil || repo == nil {
		return nil, ErrUnavailable
	}
	fields, action, err := StoryboardArguments(call)
	if err != nil {
		return nil, err
	}
	if action != "read" {
		return nil, kernel.BadAuthRequest("此路径只接受 storyboard.read")
	}
	internal, err := StoryboardCallFields(call, fields, "operationIds", "nodeId", "view", "mode", "offset", "rows", "rowIds", "fields", "missingAnyFields")
	if err != nil {
		return nil, err
	}
	result, err := adapter.ReadStoryboard(repo, userID, canvasID, internal)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	return storyboardDefaultMarkdown(raw, fields)
}
