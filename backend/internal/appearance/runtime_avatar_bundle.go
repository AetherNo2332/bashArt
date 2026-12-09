package appearance

import (
	"archive/zip"
	"io"
	"mime/multipart"
	"os"
	"path"
	"path/filepath"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Service) UploadAgentAvatarBundle(actor *model.User, header *multipart.FileHeader) (*AgentAvatarBundleImport, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	if header == nil || header.Size <= 0 || header.Size > AgentAvatarBundleMaxBytes {
		return nil, badRequest("请选择不超过 128 MiB 的 Agent 动画 ZIP")
	}
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader, ok := file.(io.ReaderAt)
	if !ok {
		return nil, badRequest("Agent 动画 ZIP 无法随机读取")
	}
	manifest, err := ValidateAgentAvatarBundleArchive(reader, header.Size)
	if err != nil {
		return nil, err
	}
	if header.Header == nil {
		header.Header = make(map[string][]string)
	}
	header.Header.Set("Content-Type", "application/zip")
	resource, err := s.media.UploadLocalResource(actor.ID, header, AgentAvatarBundleResourceKind, 0, 0, 0)
	if err != nil {
		return nil, err
	}
	return &AgentAvatarBundleImport{ResourceID: resource.ID, Manifest: manifest}, nil
}

func (s *Service) agentAvatarBundleAvailable(id string) bool {
	resource, err := s.repo.Resource(id)
	if err != nil || resource == nil || resource.Kind != AgentAvatarBundleResourceKind || resource.Provider != "local" || resource.Status != model.ResourceStatusReady {
		return false
	}
	info, err := os.Stat(filepath.Join(s.dataDir, "resources", filepath.FromSlash(resource.ObjectKey)))
	return err == nil && !info.IsDir()
}

func (s *Service) validateAgentAvatarBundleResource(actor *model.User, id, currentID string) (AgentAvatarBundleManifest, error) {
	resource, err := s.repo.Resource(id)
	if err != nil || resource == nil || resource.Kind != AgentAvatarBundleResourceKind || resource.Provider != "local" || resource.Status != model.ResourceStatusReady {
		return AgentAvatarBundleManifest{}, badRequest("Agent 动画包不存在或未就绪")
	}
	if id != currentID && resource.UserID != actor.ID {
		return AgentAvatarBundleManifest{}, kernel.Forbidden("只能启用自己上传的 Agent 动画包")
	}
	_, body, err := s.media.OpenResource(resource.UserID, id)
	if err != nil {
		return AgentAvatarBundleManifest{}, err
	}
	defer body.Close()
	reader, ok := body.(io.ReaderAt)
	if !ok {
		return AgentAvatarBundleManifest{}, badRequest("Agent 动画包无法读取")
	}
	return ValidateAgentAvatarBundleArchive(reader, resource.Size)
}

func (s *Service) AgentAvatarBundleAsset(actor *model.User, id, name string) ([]byte, string, error) {
	if !ValidAgentAvatarBundlePath(name) || name != "avatar.json" && (path.Base(name) != name || strings.ToLower(path.Ext(name)) != ".mp4") {
		return nil, "", badRequest("Agent 动画文件路径无效")
	}
	_, appearanceSetting, err := s.readAppearance()
	if err != nil {
		return nil, "", err
	}
	active := appearanceSetting.Canvas.AvatarType == "bundle" && appearanceSetting.Canvas.AvatarBundleResourceID == id
	resource, err := s.repo.Resource(id)
	if err != nil || resource == nil || resource.Kind != AgentAvatarBundleResourceKind || resource.Provider != "local" || resource.Status != model.ResourceStatusReady {
		return nil, "", kernel.NotFound("Agent 动画包不存在")
	}
	if !active {
		if actor == nil {
			return nil, "", kernel.NotFound("Agent 动画包未启用")
		}
		if err := s.requireAdmin(actor); err != nil {
			return nil, "", err
		}
		if resource.UserID != actor.ID {
			return nil, "", kernel.Forbidden("不能预览其他管理员未启用的 Agent 动画包")
		}
	}
	_, body, err := s.media.OpenResource(resource.UserID, id)
	if err != nil {
		return nil, "", err
	}
	defer body.Close()
	reader, ok := body.(io.ReaderAt)
	if !ok {
		return nil, "", badRequest("Agent 动画包无法读取")
	}
	return readAvatarBundleAsset(reader, resource.Size, name)
}

func readAvatarBundleAsset(reader io.ReaderAt, size int64, name string) ([]byte, string, error) {
	archive, err := zip.NewReader(reader, size)
	if err != nil {
		return nil, "", badRequest("Agent 动画 ZIP 损坏")
	}
	files := make(map[string]*zip.File, len(archive.File))
	for _, file := range archive.File {
		if !file.FileInfo().IsDir() && ValidAgentAvatarBundlePath(file.Name) && !IgnoredAgentAvatarMetadata(file.Name) {
			files[file.Name] = file
		}
	}
	manifestFile := files["avatar.json"]
	if manifestFile == nil {
		return nil, "", badRequest("Agent 动画包缺少 avatar.json")
	}
	manifestData, err := ReadAgentAvatarZipFile(manifestFile, AgentAvatarManifestMaxBytes)
	if err != nil {
		return nil, "", err
	}
	manifest, err := ParseAgentAvatarManifest(manifestData)
	if err != nil {
		return nil, "", err
	}
	if name == "avatar.json" {
		return manifestData, "application/json", nil
	}
	referenced := false
	for _, file := range manifest.Clips {
		if file == name {
			referenced = true
			break
		}
	}
	file := files[name]
	if !referenced || file == nil {
		return nil, "", kernel.NotFound("Agent 动画文件不存在")
	}
	data, err := ReadAgentAvatarZipFile(file, AgentAvatarBundleMaxFileBytes)
	if err != nil {
		return nil, "", err
	}
	if !ValidAgentAvatarMP4(data) {
		return nil, "", badRequest("Agent 动画文件不是有效 MP4")
	}
	return data, "video/mp4", nil
}
