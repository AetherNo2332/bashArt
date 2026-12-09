package legacymedia

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
)

func (r *Runtime) RunGeminiImageTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	if input.Mask != nil {
		return nil, errors.New("Gemini Images 不支持蒙版编辑，请移除蒙版后重试")
	}
	if len(input.ReferenceVideos) > 0 || len(input.ReferenceAudios) > 0 {
		return nil, errors.New("Gemini Images 不支持参考视频或音频")
	}
	parts := make([]provider.GeminiImageContentPart, 0, 1+len(input.ReferenceImages))
	if prompt := strings.TrimSpace(input.Prompt); prompt != "" {
		parts = append(parts, provider.GeminiImageContentPart{Text: prompt})
	}
	for _, image := range input.ReferenceImages {
		raw, mimeType, err := GeminiImageBytes(image)
		if err != nil {
			return nil, fmt.Errorf("读取 Gemini Images 参考图失败：%w", err)
		}
		parts = append(parts, provider.GeminiImageContentPart{InlineData: &provider.GeminiImageInlineData{MIMEType: mimeType, Data: base64.StdEncoding.EncodeToString(raw)}})
	}
	if len(parts) == 0 {
		return nil, errors.New("Gemini Images 请求缺少提示词或参考图")
	}
	body := provider.GeminiImageRequest{
		Contents: []provider.GeminiImageContent{{Role: "user", Parts: parts}},
		GenerationConfig: provider.GeminiImageGenerationConfig{
			ResponseModalities: []string{"TEXT", "IMAGE"},
			ImageConfig:        GeminiImageConfigFor(input.Config),
		},
	}
	if systemPrompt := strings.TrimSpace(input.Config.SystemPrompt); systemPrompt != "" {
		body.SystemInstruction = &provider.GeminiImageContent{Parts: []provider.GeminiImageContentPart{{Text: systemPrompt}}}
	}
	var payload map[string]interface{}
	path := "/models/" + url.PathEscape(input.Config.Model) + ":generateContent"
	if err := r.PostGeminiJSON(ctx, input.Config, path, body, &payload); err != nil {
		return nil, err
	}
	images, err := GeminiImageReferences(payload)
	if err != nil {
		return nil, err
	}
	return r.FinishImageResult(ctx, input.Config, images)
}

func GeminiImageConfigFor(config generation.Config) *provider.GeminiImageConfig {
	imageConfig := &provider.GeminiImageConfig{}
	size := strings.TrimSpace(config.Size)
	if size != "" && size != "auto" && strings.Count(size, ":") == 1 {
		imageConfig.AspectRatio = size
	}
	switch strings.ToLower(strings.TrimSpace(kernel.FirstNonEmpty(config.ImageResolution, config.Quality))) {
	case "low", "1k":
		imageConfig.ImageSize = "1K"
	case "medium", "2k":
		imageConfig.ImageSize = "2K"
	case "high", "4k":
		imageConfig.ImageSize = "4K"
	}
	if imageConfig.AspectRatio == "" && imageConfig.ImageSize == "" {
		return nil
	}
	return imageConfig
}

func GeminiImageBytes(media generation.Media) ([]byte, string, error) {
	raw, mimeType, err := mediaBytes(media)
	if err != nil {
		return nil, "", err
	}
	detected := http.DetectContentType(raw)
	if !strings.HasPrefix(detected, "image/") {
		return nil, "", fmt.Errorf("参考图片 MIME 类型无效：%s", detected)
	}
	if strings.HasPrefix(strings.ToLower(mimeType), "image/") {
		return raw, mimeType, nil
	}
	return raw, detected, nil
}

func GeminiImageReferences(payload map[string]interface{}) ([]protocol.MediaReference, error) {
	candidates, _ := payload["candidates"].([]interface{})
	var images []protocol.MediaReference
	for _, candidateValue := range candidates {
		candidate, _ := candidateValue.(map[string]interface{})
		content, _ := candidate["content"].(map[string]interface{})
		parts, _ := content["parts"].([]interface{})
		for _, partValue := range parts {
			part, _ := partValue.(map[string]interface{})
			inlineData, _ := part["inlineData"].(map[string]interface{})
			if inlineData == nil {
				inlineData, _ = part["inline_data"].(map[string]interface{})
			}
			if inlineData != nil {
				encoded := strings.TrimSpace(generation.StringField(inlineData, "data"))
				if encoded == "" {
					continue
				}
				mimeType, _, err := mime.ParseMediaType(kernel.FirstNonEmpty(generation.StringField(inlineData, "mimeType"), generation.StringField(inlineData, "mime_type"), "image/png"))
				if err != nil || !strings.HasPrefix(mimeType, "image/") {
					return nil, errors.New("Gemini Images 返回了非图片 MIME 类型")
				}
				images = append(images, protocol.MediaReference{DataURL: "data:" + mimeType + ";base64," + encoded})
				continue
			}
			fileData, _ := part["fileData"].(map[string]interface{})
			if fileURL := kernel.FirstNonEmpty(generation.StringField(fileData, "fileUri"), generation.StringField(fileData, "file_uri")); fileURL != "" {
				images = append(images, ImageURLReference(fileURL))
			}
		}
	}
	return images, nil
}
