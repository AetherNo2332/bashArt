package assets

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"yingce/backend/internal/model"
)

type MediaSyncScope string

const (
	MediaSyncProject  MediaSyncScope = "project"
	MediaSyncCanvas   MediaSyncScope = "canvas"
	MediaSyncResource MediaSyncScope = "resource"
)

type MediaSyncRule struct {
	Scope   MediaSyncScope `json:"scope"`
	ID      string         `json:"id"`
	Enabled bool           `json:"enabled"`
}

type MediaSyncScopes struct {
	ProjectID string `json:"projectId,omitempty"`
	CanvasID  string `json:"canvasId,omitempty"`
}

type MediaSyncBatch struct {
	Items      []MediaSyncItem `json:"items"`
	NextCursor string          `json:"nextCursor,omitempty"`
}

type MediaSyncItem struct {
	TaskID   string `json:"taskId"`
	OutputID string `json:"outputId"`
}

func (scopes MediaSyncScopes) Includes(rule MediaSyncRule) bool {
	return (rule.Scope == MediaSyncProject && rule.ID == scopes.ProjectID) || (rule.Scope == MediaSyncCanvas && rule.ID == scopes.CanvasID)
}

func (scopes MediaSyncScopes) Rules(outputID string) [3]MediaSyncRule {
	return [3]MediaSyncRule{{Scope: MediaSyncProject, ID: scopes.ProjectID}, {Scope: MediaSyncCanvas, ID: scopes.CanvasID}, {Scope: MediaSyncResource, ID: outputID}}
}

// ResolveMediaSync selects the most specific explicit rule. The default is local delivery.
func ResolveMediaSync(project, canvas, resource *bool) bool {
	for _, rule := range []*bool{resource, canvas, project} {
		if rule != nil {
			return *rule
		}
	}
	return false
}

func (rule MediaSyncRule) SettingKey(owner string) (string, error) {
	if ValidID(rule.ID) != rule.ID || rule.ID == "" || ValidID(owner) != owner || owner == "" {
		return "", fmt.Errorf("invalid media sync identity")
	}
	switch rule.Scope {
	case MediaSyncProject, MediaSyncCanvas, MediaSyncResource:
		return fmt.Sprintf("media_sync:%x", sha256.Sum256([]byte(owner+":"+string(rule.Scope)+":"+rule.ID))), nil
	}
	return "", fmt.Errorf("invalid media sync scope")
}

func HasStoredMediaObject(objectKey string, direct bool) bool {
	return objectKey != "" && !direct
}

const mediaMirrorKeyPrefix = "m:"

func MediaMirrorUploadKey(taskID, outputID string) *string {
	digest := sha256.Sum256([]byte(taskID + ":" + outputID))
	key := fmt.Sprintf("%s%x", mediaMirrorKeyPrefix, digest[:31])
	return &key
}

// A private mirror key cannot collide with a client-supplied idempotency key,
// which always hashes to hexadecimal before reaching the resource writer.
func UploadIngestMode(key *string) model.ResourceIngestMode {
	if key != nil && strings.HasPrefix(*key, mediaMirrorKeyPrefix) {
		return model.ResourceIngestModeDirectMirror
	}
	return model.ResourceIngestModeStore
}
