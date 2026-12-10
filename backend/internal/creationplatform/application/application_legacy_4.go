package application

import (
	"encoding/json"
	"reflect"
	"strings"
	"yingce/backend/internal/model"
)

func validateCreationResultMetadata(repo RunTx, userID, runID, nodeID string, before, after map[string]any) error {
	taskID := stringValue(after["taskId"])
	if taskID == "" {
		taskID = stringValue(after["generationTaskId"])
	}
	if taskID == "" {
		return creationConflict("结果回写缺少真实任务")
	}
	if err := validateCreationResultBinding(repo, userID, runID, nodeID, taskID); err != nil {
		return err
	}
	task, err := repo.TaskForUser(userID, taskID)
	if err != nil {
		return err
	}
	if task.Status != model.TaskStatusSucceeded {
		return creationConflict("生成任务尚未成功")
	}
	var result any
	if err = json.Unmarshal([]byte(task.ResultJSON), &result); err != nil {
		return err
	}
	storageKey := stringValue(after["storageKey"])
	if !strings.HasPrefix(storageKey, "resource:") || !creationResultContains(result, []string{"storageKey"}, storageKey) {
		return creationConflict("回写素材不是任务生成资源")
	}
	resource, err := repo.ResourceForUser(userID, strings.TrimPrefix(storageKey, "resource:"))
	if err != nil {
		return err
	}
	if resource.Status != model.ResourceStatusReady {
		return creationConflict("任务资源尚未就绪")
	}
	return validateCreationResultFields(repo, userID, taskID, storageKey, resource, result, before, after)
}

func creationResultContains(value any, keys []string, want any) bool {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			for _, allowed := range keys {
				if key == allowed && reflect.DeepEqual(child, want) {
					return true
				}
			}
			if creationResultContains(child, keys, want) {
				return true
			}
		}
	case []any:
		for _, child := range v {
			if creationResultContains(child, keys, want) {
				return true
			}
		}
	}
	return false
}
