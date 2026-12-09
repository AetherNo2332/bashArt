package app

import (
	"archive/zip"
	"io"
	"mime/multipart"
	"path"
	"strings"

	"yingce/backend/internal/appearance"
	"yingce/backend/internal/model"
)

const Live2DMaxBytes = appearance.Live2DMaxBytes

type Live2DImport = appearance.Live2DImport

func live2DFileName(name string) bool {
	return appearance.ValidLive2DFileName(name)
}

func validateLive2DArchive(reader io.ReaderAt, size int64) (string, error) {
	return appearance.ValidateLive2DArchive(reader, size)
}

func (s *Service) UploadLive2D(actor *model.User, header *multipart.FileHeader) (*Live2DImport, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if header == nil {
		return nil, BadAuthRequest("请选择 Live2D ZIP")
	}
	f, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entry, err := appearance.ValidateLive2DArchive(f, header.Size)
	if err != nil {
		return nil, err
	}
	header.Header.Set("Content-Type", "application/zip")
	resource, err := s.UploadLocalResource(actor.ID, header, "live2d", 0, 0, 0)
	if err != nil {
		return nil, err
	}
	return &Live2DImport{ResourceID: resource.ID, Entry: entry}, nil
}

func (s *Service) validateLive2DResource(actor *model.User, id, currentID string) (string, error) {
	resource, err := s.repo.Resource(id)
	if err != nil || resource.Kind != "live2d" || resource.Provider != "local" || resource.Status != model.ResourceStatusReady {
		return "", BadAuthRequest("Live2D 资源不存在或未就绪")
	}
	if id != currentID && resource.UserID != actor.ID {
		return "", Forbidden("只能启用自己上传的模型")
	}
	_, body, err := s.OpenResource(resource.UserID, id)
	if err != nil {
		return "", err
	}
	defer body.Close()
	reader, ok := body.(io.ReaderAt)
	if !ok {
		return "", BadAuthRequest("模型须存储在本地资源目录")
	}
	return appearance.ValidateLive2DArchive(reader, resource.Size)
}

func (s *Service) Live2DAsset(actor *model.User, id, name string) ([]byte, string, error) {
	if !live2DFileName(name) {
		return nil, "", BadAuthRequest("模型资源路径无效")
	}
	_, appearanceSetting, err := s.readAppearance()
	if err != nil {
		return nil, "", err
	}
	resource, err := s.repo.Resource(id)
	if err != nil || resource.Kind != "live2d" || resource.Provider != "local" || resource.Status != model.ResourceStatusReady {
		return nil, "", BadAuthRequest("模型资源不可用")
	}
	if appearanceSetting.Canvas.AvatarType != "live2d" || appearanceSetting.Canvas.Live2DResourceID != id {
		if err := s.RequireAdmin(actor); err != nil {
			return nil, "", err
		}
		if resource.UserID != actor.ID && appearanceSetting.Canvas.Live2DResourceID != id {
			return nil, "", Forbidden("不能预览其他管理员的未启用模型")
		}
	}
	_, body, err := s.OpenResource(resource.UserID, id)
	if err != nil {
		return nil, "", err
	}
	defer body.Close()
	reader, ok := body.(io.ReaderAt)
	if !ok {
		return nil, "", BadAuthRequest("模型资源不可读取")
	}
	z, err := zip.NewReader(reader, resource.Size)
	if err != nil {
		return nil, "", err
	}
	for _, f := range z.File {
		if f.Name != name {
			continue
		}
		mime := "application/octet-stream"
		switch strings.ToLower(path.Ext(name)) {
		case ".json":
			mime = "application/json"
		case ".png":
			mime = "image/png"
		case ".moc3":
		default:
			return nil, "", BadAuthRequest("不支持的模型资源类型")
		}
		data, err := appearance.ReadLive2DFile(f, appearance.Live2DMaxFileBytes)
		return data, mime, err
	}
	return nil, "", BadAuthRequest("模型文件不存在")
}
