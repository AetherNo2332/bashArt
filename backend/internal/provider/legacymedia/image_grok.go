package legacymedia

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/provider"
)

func (r *Runtime) RunGrokImageTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	body, path, err := GrokImageRequestBody(input)
	if err != nil {
		return nil, err
	}
	var payload generation.ImageResponse
	if err := r.PostJSON(ctx, input.Config, path, body, &payload); err != nil {
		return nil, err
	}
	return r.ImageDataURLs(ctx, input.Config, payload)
}

func GrokImageRequestBody(input generation.Input) (provider.GrokImageRequest, string, error) {
	if input.Mask != nil {
		return provider.GrokImageRequest{}, "", errors.New("Grok 图片协议不支持蒙版编辑，请移除蒙版后重试")
	}
	body := provider.GrokImageRequest{
		Model:          input.Config.Model,
		Prompt:         withSystemPrompt(input.Config, input.Prompt),
		N:              1,
		ResponseFormat: generation.GrokImageResponseFormat(input.ImageCapability),
		// Grok 图片协议用 aspect_ratio 表达画布比例；同时发送 size 会被上游按 OpenAI 枚举校验并拒绝。
		AspectRatio: NormalizeGrokImageAspectRatio(input.Config.Size),
		Resolution:  NormalizeGrokImageResolution(kernel.FirstNonEmpty(input.Config.ImageResolution, input.Config.Quality)),
	}
	if len(input.ReferenceImages) == 0 {
		return body, "/images/generations", nil
	}
	if len(input.ReferenceImages) != 1 {
		return provider.GrokImageRequest{}, "", fmt.Errorf("Grok 图片编辑只支持 1 张参考图，当前连接了 %d 张", len(input.ReferenceImages))
	}
	imageURL, err := GrokImageInputURL(input.ReferenceImages[0])
	if err != nil {
		return provider.GrokImageRequest{}, "", err
	}
	body.Image = &provider.GrokImageInput{URL: imageURL}
	return body, "/images/edits", nil
}

func NormalizeGrokImageResolution(quality string) string {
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

func NormalizeGrokImageAspectRatio(size string) string {
	raw := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(size, "×", "x")))
	if raw == "" || raw == "auto" {
		return ""
	}
	if allowedGrokRatio(raw) {
		return raw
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
	return grokDimensionRatio(w, h)
}

func GrokImageInputURL(media generation.Media) (string, error) {
	if provider.IsPublicMediaURL(strings.TrimSpace(media.URL)) {
		return strings.TrimSpace(media.URL), nil
	}
	return provider.OpenAIImageInputURL(media)
}

func allowedGrokRatio(raw string) bool {
	switch raw {
	case "1:1", "3:4", "4:3", "9:16", "16:9", "2:3", "3:2", "9:19.5", "19.5:9", "1:2", "2:1":
		return true
	}
	return false
}

func grokDimensionRatio(w, h int) string {
	ratio := float64(w) / float64(h)
	if w*9 == h*16 || (ratio >= 1.7 && ratio <= 1.8) {
		return "16:9"
	}
	if h*9 == w*16 || (ratio > 0 && ratio <= 1.0/1.7 && ratio >= 1.0/1.8) {
		return "9:16"
	}
	if w*3 == h*4 || (ratio > 1.2 && ratio < 1.4) {
		return "4:3"
	}
	if h*3 == w*4 || (ratio > 0.7 && ratio < 0.85) {
		return "3:4"
	}
	return grokExtendedDimensionRatio(w, h, ratio)
}

func grokExtendedDimensionRatio(w, h int, ratio float64) string {
	switch {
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
