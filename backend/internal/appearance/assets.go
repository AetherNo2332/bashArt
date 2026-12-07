package appearance

import (
	"encoding/binary"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"

	"yingce/backend/internal/model"
)

func AssetMaxBytes(slot string) (int64, error) {
	slot = strings.TrimSpace(slot)
	switch strings.TrimSpace(slot) {
	case AssetLogo, AssetDarkLogo:
		return logoMaxBytes, nil
	case AssetPoster, AssetUpdateImage:
		return posterMaxBytes, nil
	case AssetVideo, AssetUpdateVideo:
		return videoMaxBytes, nil
	default:
		return 0, badRequest("外观资源类型无效")
	}
}

func SlotIsVideo(slot string) bool {
	return slot == AssetVideo || slot == AssetUpdateVideo
}

func AssetSlots() []string {
	return []string{AssetLogo, AssetDarkLogo, AssetVideo, AssetPoster}
}

func ResourceID(value AppearanceSetting, slot string) string {
	switch slot {
	case AssetLogo:
		return value.LogoResourceID
	case AssetDarkLogo:
		return value.DarkLogoResourceID
	case AssetVideo:
		return value.AuthVideoResourceID
	case AssetPoster:
		return value.AuthVideoPosterResourceID
	default:
		return ""
	}
}

// ClearResourceSlot 清空指定槽位的资源引用；未登记槽位保持不变。
func ClearResourceSlot(value *AppearanceSetting, slot string) {
	switch slot {
	case AssetLogo:
		value.LogoResourceID = ""
	case AssetDarkLogo:
		value.DarkLogoResourceID = ""
	case AssetVideo:
		value.AuthVideoResourceID = ""
	case AssetPoster:
		value.AuthVideoPosterResourceID = ""
	}
}

func AssetLabel(slot string) string {
	switch slot {
	case AssetLogo:
		return "浅色模式品牌 Logo"
	case AssetDarkLogo:
		return "深色模式品牌 Logo"
	case AssetPoster:
		return "视频封面"
	case AssetVideo:
		return "品牌视频"
	case AssetUpdateImage:
		return "公告图片"
	case AssetUpdateVideo:
		return "公告视频"
	default:
		return "外观资源"
	}
}

func AssetURL(slot string, revision string) string {
	return "/api/public/appearance/assets/" + url.PathEscape(slot) + "?v=" + url.QueryEscape(revision)
}

// ValidateResourceType checks a persisted resource against the slot contract.
func ValidateResourceType(slot string, resource *model.Resource) error {
	if resource == nil || resource.Status != model.ResourceStatusReady {
		return badRequest("外观资源尚未上传完成")
	}
	mimeType := strings.ToLower(strings.TrimSpace(strings.Split(resource.MimeType, ";")[0]))
	allowed := allowedMIMETypes(slot)
	if _, exists := allowed[mimeType]; !exists {
		return badRequest("外观资源文件类型不受支持")
	}
	if SlotIsVideo(slot) && resource.Kind != "video" {
		return badRequest("该外观资源必须是视频")
	}
	if !SlotIsVideo(slot) && resource.Kind != "image" {
		return badRequest("Logo 和视频封面必须是图片资源")
	}
	return nil
}

// ValidateUpload sniffs the uploaded bytes and returns the MIME type the
// resource record must persist.
func ValidateUpload(slot string, header *multipart.FileHeader) (string, error) {
	maxBytes, err := AssetMaxBytes(slot)
	if err != nil {
		return "", err
	}
	if header == nil || header.Size <= 0 || header.Size > maxBytes {
		return "", badRequest(fmt.Sprintf("%s大小必须在 %dMB 以内", AssetLabel(slot), maxBytes>>20))
	}
	file, err := header.Open()
	if err != nil {
		return "", err
	}
	defer file.Close()
	buffer := make([]byte, 512)
	read, readErr := file.Read(buffer)
	if readErr != nil && read == 0 {
		return "", badRequest("外观资源内容无法读取")
	}
	mimeType := DetectMIME(slot, buffer[:read], header.Size)
	if _, exists := allowedMIMETypes(slot)[mimeType]; !exists {
		return "", badRequest(AssetLabel(slot) + "文件类型不受支持")
	}
	return mimeType, nil
}

func DetectMIME(slot string, data []byte, fileSize int64) string {
	mimeType := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0]))
	if !SlotIsVideo(slot) || mimeType == "video/mp4" || len(data) < 12 {
		return mimeType
	}
	// Go's generic sniffer only recognises a subset of MP4 compatible brands.
	// Accept a structurally valid ISO Base Media File Format `ftyp` first box,
	// which covers common `isom`, `iso2`, `avc1`, `M4V ` and similar MP4 files.
	boxSize := int64(binary.BigEndian.Uint32(data[:4]))
	if string(data[4:8]) == "ftyp" && boxSize >= 12 && boxSize%4 == 0 && boxSize <= fileSize {
		return "video/mp4"
	}
	return mimeType
}

func allowedMIMETypes(slot string) map[string]struct{} {
	if SlotIsVideo(slot) {
		return map[string]struct{}{"video/mp4": {}, "video/webm": {}}
	}
	return map[string]struct{}{"image/png": {}, "image/jpeg": {}, "image/webp": {}}
}
