package handler

import (
	"io"

	"yingce/backend/internal/assets"
)

// TaskMediaPort retains the existing ownership checks and media delivery rules
// behind the HTTP boundary. Descriptor serialization stays owned by assets.
type TaskMediaPort interface {
	DirectOutputMediaState(userID, outputID, taskID string) (assets.TaskMediaState, error)
	TaskMediaSyncBatch(userID, taskID string, rule assets.MediaSyncRule, after string) (assets.MediaSyncBatch, error)
	TaskMediaScopes(userID, taskID string) (assets.MediaSyncScopes, error)
	TaskMediaSyncRule(userID, taskID string, rule assets.MediaSyncRule, update bool) (*bool, error)
	MirrorTaskMedia(userID, taskID, outputID string, file io.ReadSeeker, size int64) (*assets.MediaDescriptor, error)
	TaskMediaMirror(userID, taskID, outputID string, remove bool, keepLocal ...bool) (*assets.MediaDescriptor, error)
	BrowserTaskMediaKey(userID, taskID, outputID string) (string, error)
}

// TaskReadPorts is assembled by cmd/server. Task-center queries continue to use
// their independently configured query port; identity is shared by both paths.
type TaskReadPorts struct {
	Identity CurrentUserReader
	Media    TaskMediaPort
}
