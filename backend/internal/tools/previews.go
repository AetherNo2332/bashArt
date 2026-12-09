package tools

import (
	"strings"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// ResourceReader only exposes resources owned by the requesting user.
type ResourceReader interface {
	ResourceForUser(userID, id string) (*model.Resource, error)
}

func (s *Service) validatePreviews(userID string, req ToolMutationRequest) error {
	values := append([]string{req.Cover, req.MediaURL}, req.ExtraInfo...)
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			continue
		}
		id := assets.IDFromFileURL(value)
		if id == "" {
			return kernel.BadAuthRequest("工具预览仅支持本人上传的资源")
		}
		resource, err := s.resources.ResourceForUser(userID, id)
		if err != nil {
			return err
		}
		if resource.Status != model.ResourceStatusReady {
			return kernel.BadAuthRequest("预览资源尚未上传完成")
		}
		if req.Visibility == ToolVisibilityPublic {
			return kernel.BadAuthRequest("公开工具暂不支持私人预览资源，请移除预览或改为私有")
		}
	}
	return nil
}
