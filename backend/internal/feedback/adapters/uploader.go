// Package adapters binds feedback attachment uploads to an explicit resource
// owner resolved per call.
package adapters

import (
	"mime/multipart"

	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/feedback"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type Uploader struct{ resolve func() *resource.Service }

var _ feedback.Uploader = Uploader{}

// NewUploader returns an uploader that resolves the resource service per call.
func NewUploader(resolve func() *resource.Service) Uploader { return Uploader{resolve: resolve} }

func (u Uploader) UploadFeedbackResource(userID string, header *multipart.FileHeader, kind string) (*model.Resource, error) {
	if u.resolve == nil {
		return nil, kernel.NewAppError(503, "反馈附件上传不可用")
	}
	svc := u.resolve()
	if svc == nil {
		return nil, kernel.NewAppError(503, "反馈附件上传不可用")
	}
	return svc.UploadResource(userID, header, kind, 0, 0, 0)
}
