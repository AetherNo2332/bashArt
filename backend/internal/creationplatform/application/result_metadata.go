package application

import (
	"encoding/json"
	"reflect"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

func validateCreationResultBinding(repo RunTx, userID, runID, nodeID, taskID string) error {
	items, err := repo.CreationSubmissions(userID, runID)
	if err != nil {
		return err
	}
	found := false
	for _, item := range items {
		if item.TaskID == nil || *item.TaskID != taskID {
			continue
		}
		var request taskIntent
		_ = json.Unmarshal([]byte(item.RequestJSON), &request)
		if stringValue(request.Input["nodeId"]) == nodeID {
			found = true
			break
		}
	}
	if !found {
		return creationConflict("任务不属于当前创作节点")
	}
	return nil
}
func validateCreationResultFields(repo RunTx, userID, taskID, storageKey string, resource *model.Resource, result any, before, after map[string]any) error {
	for key := range before {
		if _, ok := after[key]; !ok {
			return creationConflict("结果回写不能移除已有字段")
		}
	}
	for key, value := range after {
		if reflect.DeepEqual(value, before[key]) {
			continue
		}
		if err := validateCreationResultField(repo, userID, taskID, storageKey, resource, result, key, value); err != nil {
			return err
		}

	}
	return nil
}
func validateCreationResultField(repo RunTx, userID, taskID, storageKey string, resource *model.Resource, result any, key string, value any) error {
	switch key {
	case "taskId", "generationTaskId":
		if value != taskID {
			return creationConflict("任务引用不匹配")
		}
	case "status":
		if value != "success" {
			return creationConflict("结果状态不匹配")
		}
	case "assetId":
		items, e := repo.AssetsForUserIDs(userID, []string{stringValue(value)})
		if e != nil {
			return e
		}
		if len(items) != 1 || !assets.DocumentReferences(items[0].PayloadJSON, map[string]struct{}{resource.ID: {}}) {
			return creationConflict("素材记录不属于任务结果资源")
		}
	case "content", "storageKey", "naturalWidth", "naturalHeight", "durationMs", "bytes", "mimeType":
		resourceValue := map[string]any{"content": "/api/resources/" + resource.ID + "/file", "storageKey": storageKey, "naturalWidth": float64(resource.Width), "naturalHeight": float64(resource.Height), "durationMs": float64(resource.DurationMs), "bytes": float64(resource.Size), "mimeType": resource.MimeType}
		if reflect.DeepEqual(value, resourceValue[key]) {
			return nil
		}
		keys := map[string][]string{"content": {"url", "imageUrl", "videoUrl", "content"}, "storageKey": {"storageKey"}, "naturalWidth": {"width", "naturalWidth"}, "naturalHeight": {"height", "naturalHeight"}, "durationMs": {"durationMs"}, "bytes": {"bytes", "size"}, "mimeType": {"mimeType"}}
		if !creationResultContains(result, keys[key], value) {
			return creationConflict("回写资源字段不属于真实任务结果")
		}
	default:
		return creationConflict("结果回写试图修改手工字段")
	}
	return nil
}
