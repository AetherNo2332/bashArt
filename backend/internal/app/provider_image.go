package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func runImageTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	if input.Config.InterfaceType == string(model.ChannelInterfaceOpenAIImage) {
		if err := validateOpenAIImageInput(input); err != nil {
			return nil, err
		}
	}
	if _, ok := generation.DeclarativeProtocolAdapterForContext(ctx, input.Config.InterfaceType); ok {
		return runDeclarativeProtocolTask(ctx, input)
	}
	if input.Config.InterfaceType == string(model.ChannelInterfaceGrokImage) {
		return runGrokImageTask(ctx, input)
	}
	if input.Config.InterfaceType == string(model.ChannelInterfaceVolcengineJiMengImage) {
		return runVolcengineJiMengImageTask(ctx, input)
	}
	if model.IsVolcengineArkImageProtocol(model.ChannelInterfaceType(input.Config.InterfaceType)) {
		return runVolcengineArkImageTask(ctx, input)
	}
	if input.Config.InterfaceType == string(model.ChannelInterfaceGeminiImage) {
		return runGeminiImageTask(ctx, input)
	}
	var payload imageResponse
	if input.Mask != nil {
		// 蒙版编辑是强校验写路径：协议能力不明确时必须失败，不能静默退化为整图重绘。
		if strings.TrimSpace(input.Config.InterfaceType) != string(model.ChannelInterfaceOpenAIImage) {
			return nil, errors.New("当前渠道未声明 OpenAI Images 编辑协议，已拒绝可能忽略蒙版的整图重绘")
		}
		if len(input.ReferenceImages) == 0 {
			return nil, errors.New("蒙版编辑必须提供与蒙版同尺寸的源图片")
		}
	}
	if len(input.ReferenceImages) > 0 || input.Mask != nil {
		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writeField(writer, "model", input.Config.Model)
		writeField(writer, "prompt", withSystemPrompt(input.Config, input.Prompt))
		writeField(writer, "n", "1")
		if responseFormat := configuredImageResponseFormat(input.ImageCapability); responseFormat != "" {
			writeField(writer, "response_format", responseFormat)
		}
		if imageParameterSupported(input.ImageCapability, "output_format") {
			writeField(writer, "output_format", "png")
		}
		if imageTransparentBackgroundSupported(input.ImageCapability) && input.Config.TransparentBackground == "true" {
			writeField(writer, "background", "transparent")
		}
		if imageQualitySupported(input.ImageCapability) && input.Config.Quality != "" && !strings.EqualFold(strings.TrimSpace(input.Config.Quality), "auto") {
			writeField(writer, "quality", normalizeImageQuality(input.Config.Quality))
		}
		if key, value := imageSizeParameterWithTier(input.ImageCapability, input.Config.Size, input.Config.ImageResolution); value != "" {
			writeField(writer, key, value)
		}
		for _, image := range input.ReferenceImages {
			if err := writeMediaPart(writer, "image", image); err != nil {
				return nil, err
			}
		}
		if input.Mask != nil {
			if err := writeMediaPart(writer, "mask", *input.Mask); err != nil {
				return nil, err
			}
		}
		if err := writer.Close(); err != nil {
			return nil, err
		}
		if err := postForm(ctx, input.Config, "/images/edits", writer.FormDataContentType(), body, &payload); err != nil {
			return nil, err
		}
	} else {
		body := map[string]interface{}{
			"model":  input.Config.Model,
			"prompt": withSystemPrompt(input.Config, input.Prompt),
			"n":      1,
		}
		if responseFormat := configuredImageResponseFormat(input.ImageCapability); responseFormat != "" {
			body["response_format"] = responseFormat
		}
		if imageParameterSupported(input.ImageCapability, "output_format") {
			body["output_format"] = "png"
		}
		if imageTransparentBackgroundSupported(input.ImageCapability) && input.Config.TransparentBackground == "true" {
			body["background"] = "transparent"
		}
		if imageQualitySupported(input.ImageCapability) && input.Config.Quality != "" && !strings.EqualFold(strings.TrimSpace(input.Config.Quality), "auto") {
			body["quality"] = normalizeImageQuality(input.Config.Quality)
		}
		if key, value := imageSizeParameterWithTier(input.ImageCapability, input.Config.Size, input.Config.ImageResolution); value != "" {
			body[key] = value
		}
		if err := postJSON(ctx, input.Config, "/images/generations", body, &payload); err != nil {
			return nil, err
		}
	}
	return imageDataURLs(ctx, input.Config, payload)
}

// Validate before selecting the plugin so declarative and handwritten paths share
// the same write boundary. Invalid explicit sizes must not silently become auto.
func validateOpenAIImageInput(input canvasGenerationInput) error {
	if input.Mask != nil && len(input.ReferenceImages) == 0 {
		return errors.New("蒙版编辑必须提供与蒙版同尺寸的源图片")
	}
	raw := strings.TrimSpace(input.Config.Size)
	if raw == "" || raw == "auto" {
		return nil
	}
	size := normalizePixelSize(raw)
	widthText, heightText, ok := strings.Cut(size, "x")
	width, widthErr := strconv.Atoi(widthText)
	height, heightErr := strconv.Atoi(heightText)
	if !ok || widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return errors.New("图片尺寸无效：请选择支持的宽高比或填写正整数像素尺寸，如 1024x1024")
	}
	base, err := url.Parse(input.Config.BaseURL)
	if err == nil && strings.EqualFold(base.Hostname(), "api.ddcat.pronhubcn.com") && (width > 4096 || height > 4096) {
		return errors.New("ddcat 图片尺寸超过上游限制：宽和高均不得超过 4096 像素")
	}
	return nil
}

func runGeminiImageTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	if input.Mask != nil {
		return nil, errors.New("Gemini Images 不支持蒙版编辑，请移除蒙版后重试")
	}
	if len(input.ReferenceVideos) > 0 || len(input.ReferenceAudios) > 0 {
		return nil, errors.New("Gemini Images 不支持参考视频或音频")
	}
	parts := make([]geminiImageContentPart, 0, 1+len(input.ReferenceImages))
	if prompt := strings.TrimSpace(input.Prompt); prompt != "" {
		parts = append(parts, geminiImageContentPart{Text: prompt})
	}
	for _, image := range input.ReferenceImages {
		raw, mimeType, err := geminiImageBytes(image)
		if err != nil {
			return nil, fmt.Errorf("读取 Gemini Images 参考图失败：%w", err)
		}
		parts = append(parts, geminiImageContentPart{InlineData: &geminiImageInlineData{MIMEType: mimeType, Data: base64.StdEncoding.EncodeToString(raw)}})
	}
	if len(parts) == 0 {
		return nil, errors.New("Gemini Images 请求缺少提示词或参考图")
	}
	body := geminiImageRequest{
		Contents: []geminiImageContent{{Role: "user", Parts: parts}},
		GenerationConfig: geminiImageGenerationConfig{
			ResponseModalities: []string{"TEXT", "IMAGE"},
			ImageConfig:        geminiImageConfigFor(input.Config),
		},
	}
	if systemPrompt := strings.TrimSpace(input.Config.SystemPrompt); systemPrompt != "" {
		body.SystemInstruction = &geminiImageContent{Parts: []geminiImageContentPart{{Text: systemPrompt}}}
	}
	var payload map[string]interface{}
	path := "/models/" + url.PathEscape(input.Config.Model) + ":generateContent"
	if err := postGeminiJSON(ctx, input.Config, path, body, &payload); err != nil {
		return nil, err
	}
	images, err := geminiImageReferences(payload)
	if err != nil {
		return nil, err
	}
	return finishLegacyImageResult(ctx, input.Config, images)
}

func geminiImageConfigFor(config providerConfig) *geminiImageConfig {
	imageConfig := &geminiImageConfig{}
	size := strings.TrimSpace(config.Size)
	if size != "" && size != "auto" && strings.Count(size, ":") == 1 {
		imageConfig.AspectRatio = size
	}
	switch strings.ToLower(strings.TrimSpace(firstNonEmpty(config.ImageResolution, config.Quality))) {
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

func geminiImageBytes(media providerMedia) ([]byte, string, error) {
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

func geminiImageReferences(payload map[string]interface{}) ([]protocol.MediaReference, error) {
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
				encoded := strings.TrimSpace(stringField(inlineData, "data"))
				if encoded == "" {
					continue
				}
				mimeType, _, err := mime.ParseMediaType(firstNonEmptyString(stringField(inlineData, "mimeType"), stringField(inlineData, "mime_type"), "image/png"))
				if err != nil || !strings.HasPrefix(mimeType, "image/") {
					return nil, errors.New("Gemini Images 返回了非图片 MIME 类型")
				}
				images = append(images, protocol.MediaReference{DataURL: "data:" + mimeType + ";base64," + encoded})
				continue
			}
			fileData, _ := part["fileData"].(map[string]interface{})
			if fileURL := firstNonEmptyString(stringField(fileData, "fileUri"), stringField(fileData, "file_uri")); fileURL != "" {
				images = append(images, imageURLReference(fileURL))
			}
		}
	}
	return images, nil
}

func runGrokImageTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	body, path, err := grokImageRequestBody(input)
	if err != nil {
		return nil, err
	}
	var payload imageResponse
	if err := postJSON(ctx, input.Config, path, body, &payload); err != nil {
		return nil, err
	}
	return imageDataURLs(ctx, input.Config, payload)
}

func grokImageRequestBody(input canvasGenerationInput) (grokImageRequest, string, error) {
	if input.Mask != nil {
		return grokImageRequest{}, "", errors.New("Grok 图片协议不支持蒙版编辑，请移除蒙版后重试")
	}
	body := grokImageRequest{
		Model:          input.Config.Model,
		Prompt:         withSystemPrompt(input.Config, input.Prompt),
		N:              1,
		ResponseFormat: grokImageResponseFormat(input.ImageCapability),
		// Grok 图片协议用 aspect_ratio 表达画布比例；同时发送 size 会被上游按 OpenAI 枚举校验并拒绝。
		AspectRatio: normalizeGrokImageAspectRatio(input.Config.Size),
		Resolution:  normalizeGrokImageResolution(firstNonEmpty(input.Config.ImageResolution, input.Config.Quality)),
	}
	if len(input.ReferenceImages) == 0 {
		return body, "/images/generations", nil
	}
	if len(input.ReferenceImages) != 1 {
		return grokImageRequest{}, "", fmt.Errorf("Grok 图片编辑只支持 1 张参考图，当前连接了 %d 张", len(input.ReferenceImages))
	}
	imageURL, err := grokImageInputURL(input.ReferenceImages[0])
	if err != nil {
		return grokImageRequest{}, "", err
	}
	body.Image = &grokImageInput{URL: imageURL}
	return body, "/images/edits", nil
}

func grokImageResponseFormat(profile *ImageCapabilityConfig) string {
	if profile == nil {
		return "b64_json"
	}
	if !profile.ResponseFormat.Supported {
		return "url"
	}
	return configuredImageResponseFormat(profile)
}

// normalizeGrokImageResolution 把画布 quality（1k/2k/high…）映射为 grok2api / xAI 的 resolution。
func normalizeGrokImageResolution(quality string) string {
	raw := strings.ToLower(strings.TrimSpace(quality))
	switch raw {
	case "", "auto":
		return ""
	case "1k", "low", "standard":
		return "1k"
	case "2k", "medium", "hd", "high", "4k":
		// xAI Imagine 图片通常最高 2k；超出则夹到 2k，避免上游拒参。
		return "2k"
	default:
		return ""
	}
}

// normalizeGrokImageAspectRatio 把画布 size（如 1280x720 / 9:16）转成 grok2api / xAI 接受的 aspect_ratio。
func normalizeGrokImageAspectRatio(size string) string {
	raw := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(size, "×", "x")))
	if raw == "" || raw == "auto" {
		return ""
	}
	if strings.Contains(raw, ":") {
		switch raw {
		case "1:1", "3:4", "4:3", "9:16", "16:9", "2:3", "3:2", "9:19.5", "19.5:9", "1:2", "2:1":
			return raw
		}
	}
	parts := strings.Split(raw, "x")
	if len(parts) != 2 {
		return ""
	}
	w, wErr := strconv.Atoi(parts[0])
	h, hErr := strconv.Atoi(parts[1])
	if wErr != nil || hErr != nil || w <= 0 || h <= 0 {
		return ""
	}
	if w == h {
		return "1:1"
	}
	ratio := float64(w) / float64(h)
	switch {
	case w*9 == h*16 || (ratio >= 1.7 && ratio <= 1.8):
		return "16:9"
	case h*9 == w*16 || (ratio > 0 && ratio <= 1.0/1.7 && ratio >= 1.0/1.8):
		return "9:16"
	case w*3 == h*4 || (ratio > 1.2 && ratio < 1.4):
		return "4:3"
	case h*3 == w*4 || (ratio > 0.7 && ratio < 0.85):
		return "3:4"
	// 显式匹配 2:3 / 3:2 / 1:2 / 2:1，避免 xAI 按兜底比例裁切。
	case w*3 == h*2 || (ratio >= 0.6 && ratio < 0.72):
		return "2:3"
	case w*2 == h*3 || (ratio > 1.35 && ratio < 1.6):
		return "3:2"
	case h == w*2 || (ratio > 0.45 && ratio < 0.55):
		return "1:2"
	case w == h*2 || (ratio > 1.85 && ratio < 2.2):
		return "2:1"
	case w > h:
		return "16:9"
	default:
		return "9:16"
	}
}

func grokImageInputURL(media providerMedia) (string, error) {
	if isPublicMediaURL(strings.TrimSpace(media.URL)) {
		return strings.TrimSpace(media.URL), nil
	}
	return openAIImageInputURL(media)
}

const (
	volcengineArkImageMinPixels = 3686400
	volcengineArkImageMaxPixels = 4624220
)

func runVolcengineArkImageTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	if input.Mask != nil {
		return nil, errors.New("火山方舟图片协议不支持蒙版编辑，请移除蒙版后重试")
	}
	body, err := volcengineArkImageBody(input)
	if err != nil {
		return nil, err
	}
	var payload imageResponse
	if err := postJSON(ctx, input.Config, "/images/generations", body, &payload); err != nil {
		return nil, err
	}
	return imageDataURLs(ctx, input.Config, payload)
}

func volcengineArkImageBody(input canvasGenerationInput) (map[string]interface{}, error) {
	body := map[string]interface{}{
		"model":           input.Config.Model,
		"prompt":          withSystemPrompt(input.Config, input.Prompt),
		"n":               1,
		"response_format": "b64_json",
		"watermark":       false,
	}
	if key, value := imageSizeParameter(input.ImageCapability, input.Config.Size); value != "" {
		if key == "size" {
			value = normalizeVolcengineArkImageSize(value)
		}
		body[key] = value
	}
	if len(input.ReferenceImages) == 0 {
		return body, nil
	}
	images := make([]string, 0, len(input.ReferenceImages))
	for _, image := range input.ReferenceImages {
		url, err := openAIImageInputURL(image)
		if err != nil {
			return nil, err
		}
		images = append(images, url)
	}
	if len(images) == 1 {
		body["image"] = images[0]
	} else {
		body["image"] = images
	}
	return body, nil
}

func normalizeVolcengineArkImageSize(value string) string {
	size := normalizePixelSize(value)
	parts := strings.Split(strings.ToLower(size), "x")
	if len(parts) != 2 {
		return size
	}
	width, widthErr := strconv.Atoi(parts[0])
	height, heightErr := strconv.Atoi(parts[1])
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return size
	}
	pixels := int64(width) * int64(height)
	if pixels >= volcengineArkImageMinPixels && pixels <= volcengineArkImageMaxPixels {
		return size
	}
	targetPixels := volcengineArkImageMaxPixels
	round := math.Floor
	if pixels < volcengineArkImageMinPixels {
		targetPixels = volcengineArkImageMinPixels
		round = math.Ceil
	}
	scale := math.Sqrt(float64(targetPixels) / float64(pixels))
	width = int(round(float64(width)*scale/2)) * 2
	height = int(round(float64(height)*scale/2)) * 2
	for width > 2 && height > 2 && int64(width)*int64(height) < volcengineArkImageMinPixels {
		if width >= height {
			width += 2
		} else {
			height += 2
		}
	}
	for width > 2 && height > 2 && int64(width)*int64(height) > volcengineArkImageMaxPixels {
		if width >= height {
			width -= 2
		} else {
			height -= 2
		}
	}
	return strconv.Itoa(width) + "x" + strconv.Itoa(height)
}

func imageDataURLs(ctx context.Context, config providerConfig, payload imageResponse) (map[string]interface{}, error) {
	images := make([]protocol.MediaReference, 0, min(len(payload.Data), 32))
	for _, item := range payload.Data {
		if b64 := strings.TrimSpace(stringField(item, "b64_json")); b64 != "" {
			images = append(images, protocol.MediaReference{DataURL: "data:image/png;base64," + b64})
		} else if value := strings.TrimSpace(stringField(item, "url")); value != "" {
			images = append(images, imageURLReference(value))
		}
	}
	return finishLegacyImageResult(ctx, config, images)
}

func imageURLReference(value string) protocol.MediaReference {
	if strings.HasPrefix(value, "data:image/") {
		return protocol.MediaReference{DataURL: value}
	}
	return protocol.MediaReference{URL: value}
}

func finishLegacyImageResult(ctx context.Context, config providerConfig, references []protocol.MediaReference) (map[string]interface{}, error) {
	// Worker URL batches enter the encrypted checkpoint before any download.
	if slices.ContainsFunc(references, func(ref protocol.MediaReference) bool { return ref.URL != "" }) {
		if result, handled, err := recoverProtocolMedia(ctx, config, "image", references); handled {
			return result, err
		}
	}
	if len(references) == 0 || len(references) > 32 {
		return nil, errors.New("接口返回的图片数量无效")
	}
	images := make([]map[string]string, 0, len(references))
	remaining := maxProviderResponseBytes
	for _, ref := range references {
		if ref.URL == "" {
			mimeType, data, err := decodeProviderDataURL(ref.DataURL)
			mimeType, _, mimeErr := mime.ParseMediaType(mimeType)
			if err != nil || mimeErr != nil || !strings.HasPrefix(mimeType, "image/") || len(data) == 0 {
				return nil, errors.New("上游返回的内嵌图片无效")
			}
			images = append(images, map[string]string{"dataUrl": dataURL(mimeType, data)})
		} else {
			data, mimeType, err := downloadLegacyImage(ctx, config, ref.URL, remaining)
			if err != nil {
				return nil, err
			}
			remaining -= int64(len(data))
			images = append(images, map[string]string{"dataUrl": dataURL(mimeType, data), "mimeType": mimeType})
		}
	}
	return map[string]interface{}{"mode": "image", "images": images}, nil
}

func downloadLegacyImage(ctx context.Context, config providerConfig, value string, limit int64) ([]byte, string, error) {
	if len(value) > 16_384 || !isPublicMediaURL(value) {
		return nil, "", errors.New("上游图片地址无效")
	}
	data, mimeType, err := func() ([]byte, string, error) {
		metadata, _ := ctx.Value(providerAnalyticsKey{}).(providerAnalyticsContext)
		if metadata.Service == nil {
			return getProviderExternalBinary(withProviderRequestKind(ctx, "download"), config, value)
		}
		name, mimeType, err := metadata.Service.downloadTaskMedia(ctx, config, value, "image")
		if err != nil {
			return nil, "", err
		}
		path := metadata.Service.mediaTempPath(name)
		defer os.Remove(path)
		file, err := os.Open(path)
		if err != nil {
			return nil, "", err
		}
		defer file.Close()
		data, err := readProviderResponseBody(file, limit, mimeType, nil)
		return data, mimeType, err
	}()
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, "", context.DeadlineExceeded
		}
		return nil, "", mediaDownloadLogError(err)
	}
	mimeType, _, err = mime.ParseMediaType(normalizedMediaMimeType(mimeType, data))
	if err != nil || len(data) == 0 || int64(len(data)) > limit || strings.HasPrefix(http.DetectContentType(data), "text/") || !strings.HasPrefix(mimeType, "image/") {
		return nil, "", errors.New("上游图片结果不是有效的图片")
	}
	return data, mimeType, nil
}
