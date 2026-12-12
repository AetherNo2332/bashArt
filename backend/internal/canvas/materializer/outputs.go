package materializer

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// materializeOutputs turns the durable task result into canvas output assets and
// rows exactly once: an existing row set is reused, and a non-succeeded task
// never creates assets.
func materializeOutputs(ctx context.Context, repo *repository.Repository, options Options, task model.Task) ([]model.CanvasTaskOutput, error) {
	var out []model.CanvasTaskOutput
	err := repo.CommandTransaction(ctx, func(tx *repository.Repository) error {
		existing, err := tx.CanvasTaskOutputs(task.ID)
		if err != nil {
			return err
		}
		out = existing
		if len(existing) > 0 || task.Status != model.TaskStatusSucceeded {
			return nil
		}
		binding, err := tx.CanvasTaskBinding(task.ID)
		if err != nil {
			return err
		}
		values, err := resultValues(task.ResultJSON, binding.Mode)
		if err != nil {
			return &commands.Error{Reason: "result_resource_unavailable", Message: "生成结果尚未保存为可用资源，请恢复原任务"}
		}
		for index, value := range values {
			output, err := appendOutput(ctx, tx, options, task, binding.Mode, index, value)
			if err != nil {
				return err
			}
			out = append(out, output)
		}
		return nil
	})
	return out, err
}

// appendOutput persists one result asset and its canvas output row.
func appendOutput(ctx context.Context, tx *repository.Repository, options Options, task model.Task, mode string, index int, value map[string]any) (model.CanvasTaskOutput, error) {
	outputMode := mode
	if mode == "previs" {
		outputMode = str(value["kind"])
	}
	data, resourceID, err := outputPayload(tx, task, mode, outputMode, value)
	if err != nil {
		return model.CanvasTaskOutput{}, err
	}
	assetID := "task-output-" + task.ID + "-" + strconv.Itoa(index)
	payload := map[string]any{"id": assetID, "kind": outputMode, "title": truncate(task.Prompt, 240), "data": data, "coverUrl": data["url"], "sourceTaskId": task.ID}
	raw, err := json.Marshal(payload)
	if err != nil {
		return model.CanvasTaskOutput{}, err
	}
	if options.ValidateOutputs != nil {
		if err = options.ValidateOutputs(ctx, tx, task.UserID, 1, int64(len(raw))); err != nil {
			return model.CanvasTaskOutput{}, err
		}
	}
	now := time.Now()
	// 生成结果即为可用素材：状态取素材合同里的 confirmed（前端只接受 draft/review/confirmed/archived）。
	asset := model.Asset{ID: assetID, UserID: task.UserID, Kind: outputMode, Status: model.AssetVersionStatusConfirmed, Title: truncate(task.Prompt, 240), PayloadJSON: string(raw), CreatedAt: now, UpdatedAt: now}
	if err = tx.InsertCanvasOutputAsset(&asset); err != nil {
		return model.CanvasTaskOutput{}, err
	}
	output := model.CanvasTaskOutput{TaskID: task.ID, OutputIndex: index, OwnerID: task.UserID, AssetID: assetID, ResourceID: resourceID, Kind: outputMode, PayloadJSON: string(raw), CreatedAt: now}
	if err = tx.InsertCanvasTaskOutput(&output); err != nil {
		return model.CanvasTaskOutput{}, err
	}
	return output, nil
}

// outputPayload resolves the browser-side media contract for one result value.
// mode is the task binding mode (previs included); outputMode is the concrete
// artifact kind inside a previs result.
func outputPayload(tx *repository.Repository, task model.Task, mode, outputMode string, value map[string]any) (map[string]any, string, error) {
	data := map[string]any{}
	if outputMode == "text" {
		data["content"] = str(value["text"])
		if str(data["content"]) == "" {
			return nil, "", fmt.Errorf("text output missing")
		}
		return data, "", nil
	}
	id := ""
	for _, key := range []string{"resourceId", "storageKey", "dataUrl", "url"} {
		id = assets.ResourceID(str(value[key]))
		if key == "resourceId" && str(value[key]) != "" {
			id = str(value[key])
		}
		if id != "" {
			break
		}
	}
	if id == "" {
		return nil, "", &commands.Error{Reason: "result_resource_unavailable", Message: "生成结果尚未保存为可用资源，请恢复原任务"}
	}
	r, err := tx.ResourceForUser(task.UserID, id)
	if err != nil && !tx.IsMissing(err) {
		return nil, "", err
	}
	if err != nil || r.Status != model.ResourceStatusReady || !strings.HasPrefix(r.MimeType, outputMode+"/") {
		return nil, "", &commands.Error{Reason: "result_resource_unavailable", Message: "生成资源未就绪或类型不匹配，请恢复原任务"}
	}
	data = map[string]any{"storageKey": "resource:" + id, "dataUrl": assets.FileURL(id), "url": assets.FileURL(id), "width": r.Width, "height": r.Height, "durationMs": r.DurationMs, "bytes": r.Size, "mimeType": r.MimeType}
	// 素材合同里 hasAudio 只能是布尔值或不出现；上游没给时不写，避免写成 null 让浏览器拒收素材列表。
	if hasAudio, ok := value["hasAudio"].(bool); ok {
		data["hasAudio"] = hasAudio
	}
	if preview, ok := value["preview"].(map[string]any); ok && mode == "video" {
		previewID := str(preview["resourceId"])
		if previewID == "" {
			previewID = assets.ResourceID(str(preview["storageKey"]))
		}
		pr, e := tx.ResourceForUser(task.UserID, previewID)
		if e != nil || pr.Status != model.ResourceStatusReady || !strings.HasPrefix(pr.MimeType, "image/") {
			return nil, "", fmt.Errorf("video preview not ready or wrong kind")
		}
		data["videoPreview"] = map[string]any{"content": assets.FileURL(pr.ID), "storageKey": "resource:" + pr.ID, "width": pr.Width, "height": pr.Height, "bytes": pr.Size, "mimeType": pr.MimeType}
	}
	return data, id, nil
}

func resultValues(raw, mode string) ([]map[string]any, error) {
	var v map[string]any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil, err
	}
	if mode == "previs" {
		if str(v["resourceId"]) == "" || str(v["previewResourceId"]) == "" {
			return nil, fmt.Errorf("previs artifacts missing")
		}
		return []map[string]any{{"resourceId": v["resourceId"], "kind": "video"}, {"resourceId": v["previewResourceId"], "kind": "image"}}, nil
	}
	if mode == "text" {
		if _, ok := v["text"].(string); !ok && v["rows"] != nil {
			v = map[string]any{"text": raw}
		}
		return []map[string]any{v}, nil
	}
	if mode == "audio" {
		if audios := objectList(v["audios"]); len(audios) > 0 && len(audios) <= 100 {
			return audios, nil
		}
	}
	if mode == "image" {
		images := objectList(v["images"])
		if len(images) > 0 && len(images) <= 100 {
			return images, nil
		}
	} else if value, ok := v[mode].(map[string]any); ok {
		return []map[string]any{value}, nil
	}
	return nil, fmt.Errorf("missing %s result", mode)
}

func outputData(o model.CanvasTaskOutput) map[string]any {
	var payload map[string]any
	_ = json.Unmarshal([]byte(o.PayloadJSON), &payload)
	data, _ := payload["data"].(map[string]any)
	return data
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
