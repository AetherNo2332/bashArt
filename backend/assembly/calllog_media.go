package assembly

import (
	"context"
	"strings"

	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/capability/channeladmin/api"
	taskapi "bashart/backend/capability/task/api"
)

// callLogTaskReader is the narrow task snapshot read seam the media source
// needs; the task store satisfies it in the composition root.
type callLogTaskReader interface {
	ReadTask(ctx context.Context, taskID string) (taskapi.TaskSnapshot, error)
}

// callLogAssetReader is the narrow assets seam: metadata-only owner-scoped
// lookup plus the trusted admin byte read. The assets Module satisfies it.
type callLogAssetReader interface {
	Resource(ctx context.Context, userID, resourceID string) (assetsapi.Resource, error)
	ReadResourceAsAdmin(ctx context.Context, resourceID string) (assetsapi.Resource, []byte, error)
}

// callLogMediaSource resolves the produced media for an admin call-log read.
// It verifies the task owner matches the log owner, picks the first media
// resource (output role preferred) and re-checks the asset owner before the
// bytes are read. The media is derived on read from the task snapshot and
// assets; no media projection is persisted on the log row.
type callLogMediaSource struct {
	tasks  callLogTaskReader
	assets callLogAssetReader
}

// isMediaResourceKind reports whether the snapshot resource kind is a served
// media kind.
func isMediaResourceKind(kind string) bool {
	switch strings.TrimSpace(kind) {
	case "image", "video", "audio":
		return true
	}
	return false
}

// LocateLogMedia resolves the attached media reference for one call log. A
// missing task, a capability outside the media kinds, an owner mismatch or an
// absent media resource all surface ErrNotFound.
func (s callLogMediaSource) LocateLogMedia(ctx context.Context, log api.ApiCallLog) (api.LogMediaRef, error) {
	if strings.TrimSpace(log.TaskID) == "" {
		return api.LogMediaRef{}, api.ErrNotFound
	}
	switch strings.TrimSpace(log.Capability) {
	case "image", "video", "audio":
	default:
		return api.LogMediaRef{}, api.ErrNotFound
	}
	snap, err := s.tasks.ReadTask(ctx, log.TaskID)
	if err != nil {
		return api.LogMediaRef{}, err
	}
	if snap.UserID != log.UserID {
		return api.LogMediaRef{}, api.ErrNotFound
	}
	var chosen *taskapi.TaskResource
	for i := range snap.Resources {
		res := snap.Resources[i]
		if !isMediaResourceKind(res.Kind) {
			continue
		}
		if res.Role == "output" {
			chosen = &snap.Resources[i]
			break
		}
		if chosen == nil {
			chosen = &snap.Resources[i]
		}
	}
	if chosen == nil {
		return api.LogMediaRef{}, api.ErrNotFound
	}
	// Metadata-only read: verify the resource exists under the task owner. The
	// bytes are read once through ReadLogMedia, not here. The content type is
	// resolved by the HTTP surface from the display name / bytes.
	if _, err := s.assets.Resource(ctx, snap.UserID, chosen.ID); err != nil {
		return api.LogMediaRef{}, err
	}
	return api.LogMediaRef{
		ResourceID: chosen.ID,
		Kind:       chosen.Kind,
		Name:       chosen.Name,
		UserID:     snap.UserID,
	}, nil
}

// ReadLogMedia reads the located media bytes through the trusted assets admin
// reader and re-checks the owner. A foreign or missing resource surfaces
// ErrNotFound.
func (s callLogMediaSource) ReadLogMedia(ctx context.Context, ref api.LogMediaRef) ([]byte, error) {
	resource, data, err := s.assets.ReadResourceAsAdmin(ctx, ref.ResourceID)
	if err != nil {
		return nil, err
	}
	if resource.UserID != ref.UserID {
		return nil, api.ErrNotFound
	}
	return data, nil
}
