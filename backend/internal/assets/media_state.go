package assets

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"yingce/backend/internal/model"
)

const (
	MediaStateCleaned   = "cleaned"
	MediaStateLocalOnly = "local_only"
)

func MediaStateKey(owner, taskID, outputID string) string {
	return MediaStateKeyForUpload(owner, *MediaMirrorUploadKey(taskID, outputID))
}

func MediaStateKeyForUpload(owner, uploadKey string) string {
	return fmt.Sprintf("media_end:%x", sha256.Sum256([]byte(owner+":"+uploadKey)))
}

func GenerationOutputID(taskID string, index int) string {
	return fmt.Sprintf("generation_%x", sha256.Sum256([]byte(fmt.Sprintf("materialize:%s:%d", taskID, index))))
}

func GenerationAssetTaskID(row model.Asset) string {
	var payload struct {
		Metadata struct {
			TaskID      string `json:"taskId"`
			OutputIndex *int   `json:"outputIndex"`
		} `json:"metadata"`
	}
	if json.Unmarshal([]byte(row.PayloadJSON), &payload) != nil {
		return ""
	}
	meta := payload.Metadata
	if meta.TaskID == "" || meta.OutputIndex == nil || row.ID != GenerationOutputID(meta.TaskID, *meta.OutputIndex) {
		return ""
	}
	return meta.TaskID
}

type TaskMediaState struct {
	TaskID     string           `json:"taskId"`
	Descriptor *MediaDescriptor `json:"mediaDescriptor,omitempty"`
	LocalOnly  bool             `json:"localOnly,omitempty"`
}

func DirectTaskOutputs(raw string) []*MediaDescriptor {
	var result struct {
		Images []struct {
			Descriptor *MediaDescriptor `json:"mediaDescriptor"`
		} `json:"images"`
	}
	if json.Unmarshal([]byte(raw), &result) != nil {
		return nil
	}
	var outputs []*MediaDescriptor
	for _, image := range result.Images {
		d := image.Descriptor
		if d != nil && d.Origin == MediaOriginDirect && d.ResourceID != "" && d.Sealed != nil {
			outputs = append(outputs, d)
		}
	}
	return outputs
}
