// Package provider 汇总供应商协议 DTO、错误语义、URL 与请求规则，以及媒体输入约束。
package provider

import (
	"encoding/json"

	"yingce/backend/internal/generation"
)

// RequestAsMap 把结构化请求体转换为协议执行层使用的通用对象。
func RequestAsMap(value any) (map[string]any, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	result := make(map[string]any)
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// ProgressFromResponse 只从已成功创建/查询的响应体提取任务进度。
func ProgressFromResponse(responseBody []byte) (int, bool) {
	return generation.ProgressFromResponse(responseBody)
}

// SeedanceVideosRequest 是 Seedance 视频生成接口的请求体。
type SeedanceVideosRequest struct {
	Model              string   `json:"model"`
	Prompt             string   `json:"prompt"`
	AspectRatio        string   `json:"aspect_ratio"`
	Duration           int      `json:"duration"`
	GenerateAudio      *bool    `json:"generate_audio,omitempty"`
	ImageURL           string   `json:"image_url,omitempty"`
	ReferenceImageURLs []string `json:"reference_image_urls,omitempty"`
	ImageURLs          []string `json:"image_urls,omitempty"`
	ReferenceVideos    []string `json:"reference_videos,omitempty"`
	ReferenceAudios    []string `json:"reference_audios,omitempty"`
}

// GrokImageRequest 是 xAI / grok2api 图片生成接口的请求体。
type GrokImageRequest struct {
	Model          string          `json:"model"`
	Prompt         string          `json:"prompt"`
	Image          *GrokImageInput `json:"image,omitempty"`
	N              int             `json:"n"`
	ResponseFormat string          `json:"response_format,omitempty"`
	AspectRatio    string          `json:"aspect_ratio,omitempty"`
	// Resolution 对应 xAI / grok2api 的 resolution（常见 1k / 2k）。
	Resolution string `json:"resolution,omitempty"`
}

// GrokImageInput 是 Grok 图片编辑的参考图。
type GrokImageInput struct {
	URL string `json:"url"`
}

// GeminiImageRequest 是 Gemini 图片生成接口的请求体。
type GeminiImageRequest struct {
	Contents          []GeminiImageContent        `json:"contents"`
	SystemInstruction *GeminiImageContent         `json:"systemInstruction,omitempty"`
	GenerationConfig  GeminiImageGenerationConfig `json:"generationConfig"`
}

// GeminiImageContent 是 Gemini 请求中的一条消息。
type GeminiImageContent struct {
	Role  string                   `json:"role,omitempty"`
	Parts []GeminiImageContentPart `json:"parts"`
}

// GeminiImageContentPart 是 Gemini 消息中的文本或内嵌媒体片段。
type GeminiImageContentPart struct {
	Text       string                 `json:"text,omitempty"`
	InlineData *GeminiImageInlineData `json:"inlineData,omitempty"`
}

// GeminiImageInlineData 是 Gemini 内嵌 base64 媒体。
type GeminiImageInlineData struct {
	MIMEType string `json:"mimeType"`
	Data     string `json:"data"`
}

// GeminiImageGenerationConfig 是 Gemini 图片生成的输出配置。
type GeminiImageGenerationConfig struct {
	ResponseModalities []string           `json:"responseModalities"`
	ImageConfig        *GeminiImageConfig `json:"imageConfig,omitempty"`
}

// GeminiImageConfig 是 Gemini 图片尺寸配置。
type GeminiImageConfig struct {
	AspectRatio string `json:"aspectRatio,omitempty"`
	ImageSize   string `json:"imageSize,omitempty"`
}

// SeedanceAgentPlanRequest 是方舟 Agent Plan 视频接口的请求体。
type SeedanceAgentPlanRequest struct {
	Model         string                   `json:"model"`
	Content       []map[string]interface{} `json:"content"`
	Ratio         string                   `json:"ratio"`
	Resolution    string                   `json:"resolution"`
	Duration      int                      `json:"duration"`
	GenerateAudio *bool                    `json:"generate_audio,omitempty"`
	Watermark     *bool                    `json:"watermark,omitempty"`
}
