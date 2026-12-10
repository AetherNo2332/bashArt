package poselibrary

import (
	"net/http"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// ResourceImportRequest contains a validated local image and its stable upload identity.
// UploadIdentity must be passed unchanged to the resource upload capability.
type ResourceImportRequest struct {
	FileName       string
	Data           []byte
	Width          int
	Height         int
	UploadIdentity string
}

// ResourceImporter is assembled from the existing resource upload capability.
// It must enforce user ownership, pending conflicts, ready reuse, failed-upload
// retries and quota reservation/commit/release, and return their original errors.
type ResourceImporter func(userID string, req ResourceImportRequest) (*model.Resource, error)

type UseResult struct {
	ItemID   string          `json:"itemId"`
	Name     string          `json:"name"`
	Angle    string          `json:"angle"`
	Category string          `json:"category"`
	Resource *model.Resource `json:"resource"`
}

// UseItems copies the selected images into resources owned by the actor.
// Validate and read the complete selection before importing any resource.
func (s *Service) UseItems(actor *model.User, ids []string) ([]UseResult, error) {
	sources, err := s.ImagesForUse(actor, ids)
	if err != nil {
		return nil, err
	}
	if s.importResource == nil {
		return nil, kernel.NewAppError(http.StatusServiceUnavailable, "姿势库资源导入尚未配置")
	}
	results := make([]UseResult, 0, len(sources))
	for _, source := range sources {
		width, height := source.Item.Width, source.Item.Height
		if width <= 0 || height <= 0 {
			if decodedWidth, decodedHeight := assets.ImageDimensions(source.Data); decodedWidth > 0 && decodedHeight > 0 {
				width, height = decodedWidth, decodedHeight
			}
		}
		resource, err := s.importResource(actor.ID, ResourceImportRequest{
			FileName:       source.FileName,
			Data:           source.Data,
			Width:          width,
			Height:         height,
			UploadIdentity: "pose-library:" + source.Item.ID + ":" + source.Item.ImageSHA256,
		})
		if err != nil {
			return nil, err
		}
		results = append(results, UseResult{ItemID: source.Item.ID, Name: source.Item.Name, Angle: source.Item.Angle, Category: source.Item.Category, Resource: resource})
	}
	return results, nil
}
