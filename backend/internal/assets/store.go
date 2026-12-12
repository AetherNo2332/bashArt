package assets

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// ErrInvalidGeneratedDataURL 标记无法解析的内联媒体。
var ErrInvalidGeneratedDataURL = errors.New("生成内容 data URL 无效")

// NormalizeResourceKind 以显式 kind 为准，否则按 MIME 前缀归类；未知格式归为 file。
func NormalizeResourceKind(kind string, mimeType string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case "image", "video", "audio", "file":
		return kind
	}
	if strings.HasPrefix(mimeType, "image/") {
		return "image"
	}
	if strings.HasPrefix(mimeType, "video/") {
		return "video"
	}
	if strings.HasPrefix(mimeType, "audio/") {
		return "audio"
	}
	return "file"
}

// UploadedResourceKind 区分可内联媒体与必须走受控附件的文件。
func UploadedResourceKind(mimeType string) string {
	if !InlineMediaType(mimeType) {
		return "file"
	}
	return NormalizeResourceKind("", mimeType)
}

// ExtensionFromMimeType 给出生成媒体的稳定扩展名，未知类型回落 bin。
func ExtensionFromMimeType(mimeType string) string {
	for _, candidate := range []struct{ fragment, ext string }{
		{"png", "png"}, {"jpeg", "jpg"}, {"webp", "webp"}, {"gif", "gif"},
		{"mp4", "mp4"}, {"webm", "webm"}, {"mpeg", "mp3"}, {"wav", "wav"},
	} {
		if strings.Contains(mimeType, candidate.fragment) {
			return candidate.ext
		}
	}
	return "bin"
}

// ResourceFileExtension 依次使用原文件扩展名、MIME 注册表与媒体类型默认值。
func ResourceFileExtension(fileName string, mimeType string, kind string) string {
	if ext := strings.ToLower(filepath.Ext(strings.TrimSpace(fileName))); ext != "" && ext != "." {
		return ext
	}
	cleanMimeType := strings.TrimSpace(strings.Split(mimeType, ";")[0])
	if extensions, err := mime.ExtensionsByType(cleanMimeType); err == nil && len(extensions) > 0 {
		return strings.ToLower(extensions[0])
	}
	switch kind {
	case "image":
		return ".png"
	case "video":
		return ".mp4"
	case "audio":
		return ".mp3"
	default:
		return ".bin"
	}
}

// SafeObjectSegment 把用户 ID 等外部值收敛到对象键允许的字符集。
func SafeObjectSegment(value string) string {
	value = strings.TrimSpace(value)
	value = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, value)
	return strings.Trim(value, "-")
}

// NonEmptySegments 逐个清理路径段，丢弃空段与根，避免对象键出现连续斜杠或越界。
func NonEmptySegments(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.Trim(strings.TrimSpace(path.Clean("/"+value)), "/")
		if value != "" && value != "." {
			result = append(result, value)
		}
	}
	return result
}

// LocalObjectKey 是本地存储的对象键：users/<user>/<kind>/<date>/<id><ext>。
func LocalObjectKey(userID string, kind string, fileName string, mimeType string, now time.Time, identity string) string {
	ext := ResourceFileExtension(fileName, mimeType, kind)
	return path.Join("users", SafeObjectSegment(userID), kind, now.Format("2006/01/02"), identity+ext)
}

// OSSObjectKey 在本地键前加配置前缀，保持对象存储中的租户隔离。
func OSSObjectKey(pathPrefix string, userID string, kind string, fileName string, mimeType string, now time.Time, identity string) string {
	ext := ResourceFileExtension(fileName, mimeType, kind)
	parts := []string{pathPrefix, "users", SafeObjectSegment(userID), kind, now.Format("2006/01/02"), identity + ext}
	return strings.Trim(strings.Join(NonEmptySegments(parts), "/"), "/")
}

// NormalizedUploadKey 把客户端幂等标识折叠为定长摘要，避免把外部字符串写入索引。
func NormalizedUploadKey(values []string) *string {
	if len(values) == 0 || strings.TrimSpace(values[0]) == "" {
		return nil
	}
	digest := sha256.Sum256([]byte(strings.TrimSpace(values[0])))
	value := hex.EncodeToString(digest[:])
	return &value
}

// ValidateUploadIdentity 保证同一幂等键只对应同一份字节，冲突时 fail closed。
func ValidateUploadIdentity(resource *model.Resource, kind, mimeType string, size int64) error {
	if resource == nil {
		return kernel.BadAuthRequest("资源不存在")
	}
	if resource.Size != size || resource.Kind != kind || resource.MimeType != mimeType {
		return kernel.NewAppError(http.StatusConflict, "上传幂等标识已用于其他文件")
	}
	return nil
}

// InlineMediaValue 找出需要落盘的 data URL 字段，覆盖生成结果与画布预览的既有键名。
func InlineMediaValue(item map[string]interface{}) string {
	for _, key := range []string{"dataUrl", "content", "url", "coverUrl"} {
		if text, ok := item[key].(string); ok && (strings.HasPrefix(text, "data:image/") || strings.HasPrefix(text, "data:video/") || strings.HasPrefix(text, "data:audio/")) {
			return text
		}
	}
	return ""
}

// DecodeDataURL 只接受 base64 data URL，并强制单文件上限。
// limit 在解码成功后才求值：格式错误不应触发无关的运行时策略读取。
func DecodeDataURL(value string, limit func() (int64, error)) (string, []byte, error) {
	header, encoded, ok := strings.Cut(value, ",")
	if !ok || !strings.HasPrefix(header, "data:") || !strings.HasSuffix(strings.ToLower(header), ";base64") {
		return "", nil, fmt.Errorf("%w：格式无效", ErrInvalidGeneratedDataURL)
	}
	mimeType := strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64")
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", nil, fmt.Errorf("%w：base64 解码失败：%v", ErrInvalidGeneratedDataURL, err)
	}
	if limit != nil {
		maxBytes, err := limit()
		if err != nil {
			return "", nil, err
		}
		if maxBytes > 0 && int64(len(data)) > maxBytes {
			return "", nil, fmt.Errorf("单个生成资源超过 %dMB", maxBytes>>20)
		}
	}
	return mimeType, data, nil
}

// PersistValueMode 是生成媒体落盘的两种历史语义：新生成结果计配额，
// 历史数据迁移跳过坏 data URL 且不重复计配额。
type PersistValueMode struct {
	SkipInvalidDataURL bool
	EnforceQuota       bool
}

var (
	GeneratedValueMode = PersistValueMode{EnforceQuota: true}
	LegacyValueMode    = PersistValueMode{SkipInvalidDataURL: true}
)

// GeneratedMediaPlan 是落盘前的命名、尺寸与容量决策。
type GeneratedMediaPlan struct {
	Kind     string
	FileName string
	MimeType string
	Width    int
	Height   int
	Bytes    int64
}

// PlanGeneratedMedia 对图片补齐实际尺寸；视频/音频保留调用方上报的元数据。
func PlanGeneratedMedia(mimeType string, data []byte, width int, height int) GeneratedMediaPlan {
	kind := NormalizeResourceKind("", mimeType)
	if kind == "image" && (width <= 0 || height <= 0) {
		if decodedWidth, decodedHeight := ImageDimensions(data); decodedWidth > 0 && decodedHeight > 0 {
			width, height = decodedWidth, decodedHeight
		}
	}
	return GeneratedMediaPlan{
		Kind: kind, FileName: "generated." + ExtensionFromMimeType(mimeType),
		MimeType: mimeType, Width: width, Height: height, Bytes: int64(len(data)),
	}
}

// ImageDimensions 解析图片头；无法识别时返回 0,0 由调用方回落原始值。
func ImageDimensions(data []byte) (int, int) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return config.Width, config.Height
}

// IntValue 兼容 JSON 解码出的数字类型。
func IntValue(value interface{}) int {
	switch number := value.(type) {
	case float64:
		return int(number)
	case int:
		return number
	case int64:
		return int(number)
	case json.Number:
		value, err := number.Int64()
		if err == nil {
			return int(value)
		}
		decimal, _ := number.Float64()
		return int(decimal)
	default:
		return 0
	}
}
