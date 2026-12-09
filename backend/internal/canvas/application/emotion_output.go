package application

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"strings"
	"yingce/backend/internal/assets"
	resourceapi "yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
	tasks "yingce/backend/internal/task/canvasbinding"
)

// Local image transformation runs before the materialization transaction. It
// accesses only owner-checked resources and stores with a stable upload identity.
func (s *OutputProcessor) PrepareCanvasTaskOutput(ctx context.Context, task model.Task, binding model.CanvasTaskBinding) (model.Task, error) {
	if binding.Mode != "image" || binding.ResultContextJSON == "" || task.Status != model.TaskStatusSucceeded {
		return task, nil
	}
	if task.UserID != binding.OwnerID || binding.Mode != "image" {
		return task, fmt.Errorf("invalid image result binding")
	}
	var edit tasks.EmotionContext
	if err := json.Unmarshal([]byte(binding.ResultContextJSON), &edit); err != nil {
		return task, err
	}
	uploadKey := assets.NormalizedUploadKey([]string{"canvas-emotion-result:" + task.ID})
	resource, err := s.resources.ResourceForUploadKey(task.UserID, uploadKey)
	if err != nil {
		return task, err
	}
	if resource == nil || resource.Status != model.ResourceStatusReady {
		resource, err = s.storeEmotionComposite(ctx, task, edit, uploadKey)
		if err != nil {
			return task, err
		}
	}
	raw, err := json.Marshal(map[string]any{"mode": "image", "images": []any{map[string]any{"storageKey": "resource:" + resource.ID, "dataUrl": assets.FileURL(resource.ID), "width": resource.Width, "height": resource.Height, "bytes": resource.Size, "mimeType": resource.MimeType}}})
	if err != nil {
		return task, err
	}
	task.ResultJSON = string(raw)
	return task, nil
}
func (s *OutputProcessor) readCanvasTaskImage(ctx context.Context, owner, id string) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resource, reader, err := s.resources.OpenResource(owner, id)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	if !strings.HasPrefix(resource.MimeType, "image/") || resource.Size > 64<<20 {
		return nil, fmt.Errorf("image resource too large or wrong kind")
	}
	raw, err := io.ReadAll(io.LimitReader(reader, (64<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > 64<<20 {
		return nil, fmt.Errorf("image resource exceeds byte limit")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if config.Width < 1 || config.Height < 1 || int64(config.Width)*int64(config.Height) > 32_000_000 {
		return nil, fmt.Errorf("image exceeds pixel limit")
	}
	decoded, _, err := image.Decode(bytes.NewReader(raw))
	return decoded, err
}

func (s *OutputProcessor) renderEmotionComposite(ctx context.Context, task model.Task, edit tasks.EmotionContext) ([]byte, int, int, error) {
	var result struct {
		Images []struct {
			StorageKey string `json:"storageKey"`
			DataURL    string `json:"dataUrl"`
		}
	}
	if err := json.Unmarshal([]byte(task.ResultJSON), &result); err != nil || len(result.Images) < 1 {
		return nil, 0, 0, fmt.Errorf("emotion generated image missing")
	}
	id := assets.ResourceID(result.Images[0].StorageKey)
	if id == "" {
		id = assets.ResourceID(result.Images[0].DataURL)
	}
	if id == "" {
		return nil, 0, 0, fmt.Errorf("emotion output is not a stored resource")
	}
	source, err := s.readCanvasTaskImage(ctx, task.UserID, edit.SourceResourceID)
	if err != nil {
		return nil, 0, 0, err
	}
	generated, err := s.readCanvasTaskImage(ctx, task.UserID, id)
	if err != nil {
		return nil, 0, 0, err
	}
	combined, err := tasks.CompositeEmotion(source, generated, edit.EditRegion, edit.FaceBox)
	if err != nil {
		return nil, 0, 0, err
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, combined); err != nil {
		return nil, 0, 0, err
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, 0, err
	}
	return encoded.Bytes(), combined.Bounds().Dx(), combined.Bounds().Dy(), nil
}
func (s *OutputProcessor) storeEmotionComposite(ctx context.Context, task model.Task, edit tasks.EmotionContext, uploadKey *string) (*model.Resource, error) {
	encoded, width, height, err := s.renderEmotionComposite(ctx, task, edit)
	if err != nil {
		return nil, err
	}
	day, err := s.resources.ReserveGeneratedResourceQuota(task.UserID, int64(len(encoded)))
	if err != nil {
		return nil, err
	}
	saved, _, err := s.resources.StoreResourceWithWriter(resourceapi.WriteRequest{UserID: task.UserID, Kind: "image", FileName: "emotion.png", MimeType: "image/png", Size: int64(len(encoded)), Width: width, Height: height, UploadKey: uploadKey}, bytes.NewReader(encoded), s.resources.StoreResourceObject)
	if err != nil {
		s.resources.ReleaseUserUploadQuota(task.UserID, day, int64(len(encoded)))
		return nil, err
	}
	s.resources.CommitUserUploadQuota(task.UserID, int64(len(encoded)))
	return saved, nil
}
