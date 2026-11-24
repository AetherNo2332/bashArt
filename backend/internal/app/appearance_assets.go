package app

// 外观资源槽位的解析与校验：Logo / 品牌视频 / 视频封面 / 联系二维码共用一套
// 「槽位 → 资源 ID → 公开地址」的映射。单独成文件是为了让 appearance.go 只保留
// 设置读写与归一化逻辑（架构守卫对单文件行数有上限）。

import (
	"encoding/binary"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"

	"yingce/backend/internal/model"
)

func AppearanceAssetMaxBytes(slot string) (int64, error) {
	slot = strings.TrimSpace(slot)
	switch strings.TrimSpace(slot) {
	case AppearanceAssetLogo, AppearanceAssetDarkLogo:
		return appearanceLogoMaxBytes, nil
	case AppearanceAssetContactQR:
		return appearanceContactQRMaxBytes, nil
	case AppearanceAssetPoster, AppearanceAssetUpdateImage:
		return appearancePosterMaxBytes, nil
	case AppearanceAssetVideo, AppearanceAssetUpdateVideo:
		return appearanceVideoMaxBytes, nil
	default:
		return 0, BadAuthRequest("外观资源类型无效")
	}
}

func appearanceSlotIsVideo(slot string) bool {
	return slot == AppearanceAssetVideo || slot == AppearanceAssetUpdateVideo
}

func appearanceAssetSlots() []string {
	return []string{AppearanceAssetLogo, AppearanceAssetDarkLogo, AppearanceAssetVideo, AppearanceAssetPoster, AppearanceAssetContactQR}
}

func validateAppearanceResourceType(slot string, resource *model.Resource) error {
	if resource == nil || resource.Status != model.ResourceStatusReady {
		return BadAuthRequest("外观资源尚未上传完成")
	}
	mimeType := strings.ToLower(strings.TrimSpace(strings.Split(resource.MimeType, ";")[0]))
	allowed := appearanceAllowedMIMETypes(slot)
	if _, exists := allowed[mimeType]; !exists {
		return BadAuthRequest("外观资源文件类型不受支持")
	}
	if appearanceSlotIsVideo(slot) && resource.Kind != "video" {
		return BadAuthRequest("该外观资源必须是视频")
	}
	if !appearanceSlotIsVideo(slot) && resource.Kind != "image" {
		return BadAuthRequest("Logo 和视频封面必须是图片资源")
	}
	return nil
}

func validateAppearanceUpload(slot string, header *multipart.FileHeader) (string, error) {
	maxBytes, err := AppearanceAssetMaxBytes(slot)
	if err != nil {
		return "", err
	}
	if header == nil || header.Size <= 0 || header.Size > maxBytes {
		return "", BadAuthRequest(fmt.Sprintf("%s大小必须在 %dMB 以内", appearanceAssetLabel(slot), maxBytes>>20))
	}
	file, err := header.Open()
	if err != nil {
		return "", err
	}
	defer file.Close()
	buffer := make([]byte, 512)
	read, readErr := file.Read(buffer)
	if readErr != nil && read == 0 {
		return "", BadAuthRequest("外观资源内容无法读取")
	}
	mimeType := detectAppearanceMIME(slot, buffer[:read], header.Size)
	if _, exists := appearanceAllowedMIMETypes(slot)[mimeType]; !exists {
		return "", BadAuthRequest(appearanceAssetLabel(slot) + "文件类型不受支持")
	}
	return mimeType, nil
}

func detectAppearanceMIME(slot string, data []byte, fileSize int64) string {
	mimeType := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0]))
	if !appearanceSlotIsVideo(slot) || mimeType == "video/mp4" || len(data) < 12 {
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

func appearanceAllowedMIMETypes(slot string) map[string]struct{} {
	if appearanceSlotIsVideo(slot) {
		return map[string]struct{}{"video/mp4": {}, "video/webm": {}}
	}
	return map[string]struct{}{"image/png": {}, "image/jpeg": {}, "image/webp": {}}
}

func appearanceAssetLabel(slot string) string {
	switch slot {
	case AppearanceAssetLogo:
		return "浅色模式品牌 Logo"
	case AppearanceAssetDarkLogo:
		return "深色模式品牌 Logo"
	case AppearanceAssetPoster:
		return "视频封面"
	case AppearanceAssetVideo:
		return "品牌视频"
	case AppearanceAssetContactQR:
		return "联系二维码"
	case AppearanceAssetUpdateImage:
		return "公告图片"
	case AppearanceAssetUpdateVideo:
		return "公告视频"
	default:
		return "外观资源"
	}
}

func appearanceResourceID(value AppearanceSetting, slot string) string {
	switch slot {
	case AppearanceAssetLogo:
		return value.LogoResourceID
	case AppearanceAssetDarkLogo:
		return value.DarkLogoResourceID
	case AppearanceAssetVideo:
		return value.AuthVideoResourceID
	case AppearanceAssetPoster:
		return value.AuthVideoPosterResourceID
	case AppearanceAssetContactQR:
		return value.ContactQRResourceID
	default:
		return ""
	}
}

func appearanceAssetURL(slot string, revision string) string {
	return "/api/public/appearance/assets/" + url.PathEscape(slot) + "?v=" + url.QueryEscape(revision)
}
