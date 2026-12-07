package appearance

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"path"
	"strings"
	"unicode"
)

const AgentAvatarBundleMaxBytes int64 = 128 << 20

const (
	AgentAvatarBundleResourceKind        = "agent-avatar-bundle"
	agentAvatarBundleMaxExpanded  uint64 = 384 << 20
	agentAvatarBundleMaxFileBytes int64  = 64 << 20
	agentAvatarBundleMaxEntries          = 128
	agentAvatarManifestMaxBytes   int64  = 2 << 20
)

// Exported so app's Service methods can read bundle entries with the same
// limits instead of duplicating them.
const (
	AgentAvatarBundleMaxFileBytes = agentAvatarBundleMaxFileBytes
	AgentAvatarManifestMaxBytes   = agentAvatarManifestMaxBytes
)

type AgentAvatarBundleManifest struct {
	Version int               `json:"version"`
	Width   int               `json:"width"`
	Height  int               `json:"height"`
	Clips   map[string]string `json:"clips"`
}

type AgentAvatarBundleImport struct {
	ResourceID string                    `json:"resourceId"`
	Manifest   AgentAvatarBundleManifest `json:"manifest"`
}

func ValidAgentAvatarBundlePath(name string) bool {
	return name != "" && len(name) <= 128 && path.Clean(name) == name && !path.IsAbs(name) &&
		!strings.ContainsAny(name, "\\:%?#") && strings.IndexFunc(name, unicode.IsControl) == -1
}

func IgnoredAgentAvatarMetadata(name string) bool {
	return name == ".DS_Store" || strings.HasPrefix(name, "__MACOSX/") || strings.HasPrefix(path.Base(name), "._")
}

func ReadAgentAvatarZipFile(file *zip.File, maxBytes int64) ([]byte, error) {
	return readAgentAvatarZipFile(file, maxBytes)
}

func readAgentAvatarZipFile(file *zip.File, maxBytes int64) ([]byte, error) {
	if file.UncompressedSize64 > uint64(maxBytes) {
		return nil, badRequest("动画包文件超过大小限制")
	}
	reader, err := file.Open()
	if err != nil {
		return nil, badRequest("动画包文件损坏")
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes || uint64(len(data)) != file.UncompressedSize64 {
		return nil, badRequest("动画包文件损坏或超过大小限制")
	}
	return data, nil
}

func ParseAgentAvatarManifest(data []byte) (AgentAvatarBundleManifest, error) {
	var manifest AgentAvatarBundleManifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return manifest, badRequest("avatar.json 格式无效")
	}
	if decoder.Decode(new(any)) != io.EOF || manifest.Version != 1 || manifest.Width < 1 || manifest.Width > 4096 || manifest.Height < 1 || manifest.Height > 4096 || len(manifest.Clips) == 0 || len(manifest.Clips) > 64 {
		return manifest, badRequest("avatar.json 版本、尺寸或 clips 无效")
	}
	for id, file := range manifest.Clips {
		if !ValidAvatarClipID(id) || !ValidAgentAvatarBundlePath(file) || path.Base(file) != file || strings.ToLower(path.Ext(file)) != ".mp4" {
			return manifest, badRequest("avatar.json 包含无效的动画名称或 MP4 路径")
		}
	}
	return manifest, nil
}

func ValidAgentAvatarMP4(data []byte) bool {
	if len(data) < 12 {
		return false
	}
	sample := data
	if len(sample) > 512 {
		sample = sample[:512]
	}
	return DetectMIME(AssetVideo, sample, int64(len(data))) == "video/mp4"
}

// ValidateAgentAvatarBundleArchive 校验 ZIP 结构、清单和引用完整性。
func ValidateAgentAvatarBundleArchive(reader io.ReaderAt, size int64) (AgentAvatarBundleManifest, error) {
	files, err := scanAgentAvatarArchive(reader, size)
	if err != nil {
		return AgentAvatarBundleManifest{}, err
	}
	manifestFile := files["avatar.json"]
	if manifestFile == nil {
		return AgentAvatarBundleManifest{}, badRequest("动画包缺少根目录 avatar.json")
	}
	manifestBytes, err := readAgentAvatarZipFile(manifestFile, agentAvatarManifestMaxBytes)
	if err != nil {
		return AgentAvatarBundleManifest{}, err
	}
	manifest, err := ParseAgentAvatarManifest(manifestBytes)
	if err != nil {
		return AgentAvatarBundleManifest{}, err
	}
	if err := verifyAgentAvatarClips(manifest, files); err != nil {
		return AgentAvatarBundleManifest{}, err
	}
	return manifest, nil
}

// scanAgentAvatarArchive 收集根目录普通文件，并拒绝重复名、超限和多余类型。
func scanAgentAvatarArchive(reader io.ReaderAt, size int64) (map[string]*zip.File, error) {
	if size <= 0 || size > AgentAvatarBundleMaxBytes {
		return nil, badRequest("Agent 动画包须为非空 ZIP 且不超过 128 MiB")
	}
	archive, err := zip.NewReader(reader, size)
	if err != nil {
		return nil, badRequest("无法读取 Agent 动画 ZIP")
	}
	if len(archive.File) > agentAvatarBundleMaxEntries {
		return nil, badRequest("Agent 动画 ZIP 最多 128 个条目")
	}
	files := make(map[string]*zip.File)
	folded := make(map[string]struct{})
	var total uint64
	for _, file := range archive.File {
		name := strings.TrimSuffix(file.Name, "/")
		if !ValidAgentAvatarBundlePath(name) {
			return nil, badRequest("动画包包含非法路径")
		}
		if IgnoredAgentAvatarMetadata(name) || file.FileInfo().IsDir() {
			continue
		}
		if !file.Mode().IsRegular() || strings.Contains(name, "/") {
			return nil, badRequest("动画包仅允许根目录中的普通文件")
		}
		key := strings.ToLower(name)
		if _, exists := folded[key]; exists {
			return nil, badRequest("动画包包含重复文件名")
		}
		folded[key] = struct{}{}
		if name != "avatar.json" && strings.ToLower(path.Ext(name)) != ".mp4" {
			return nil, badRequest("动画包只允许 avatar.json 和 MP4 文件")
		}
		if file.UncompressedSize64 > uint64(agentAvatarBundleMaxFileBytes) || total > agentAvatarBundleMaxExpanded-file.UncompressedSize64 {
			return nil, badRequest("动画包解压内容超过 384 MiB 限制")
		}
		total += file.UncompressedSize64
		files[name] = file
	}
	return files, nil
}

// verifyAgentAvatarClips 校验每个 clip 引用的 MP4 存在、唯一且内容有效。
func verifyAgentAvatarClips(manifest AgentAvatarBundleManifest, files map[string]*zip.File) error {
	usedFiles := make(map[string]struct{}, len(manifest.Clips))
	for _, fileName := range manifest.Clips {
		file := files[fileName]
		if file == nil {
			return badRequest("avatar.json 引用的 MP4 不存在：" + fileName)
		}
		if _, used := usedFiles[fileName]; used {
			return badRequest("多个动画不能重复引用同一个 MP4：" + fileName)
		}
		usedFiles[fileName] = struct{}{}
		data, err := readAgentAvatarZipFile(file, agentAvatarBundleMaxFileBytes)
		if err != nil {
			return err
		}
		if !ValidAgentAvatarMP4(data) {
			return badRequest("动画文件不是有效 MP4：" + fileName)
		}
	}
	if len(usedFiles) != len(files)-1 {
		return badRequest("动画包包含未在 avatar.json 中引用的 MP4")
	}
	return nil
}
