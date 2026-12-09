package legacymedia

import (
	"bytes"
	"context"
	"errors"
	"mime/multipart"
	"net/url"
	"strconv"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
)

func (r *Runtime) RunImageTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	if input.Config.InterfaceType == string(model.ChannelInterfaceOpenAIImage) {
		if err := ValidateOpenAIImageInput(input); err != nil {
			return nil, err
		}
	}
	if _, ok := generation.DeclarativeProtocolAdapterForContext(ctx, input.Config.InterfaceType); ok {
		return r.RunDeclarative(ctx, input)
	}
	if input.Config.InterfaceType == string(model.ChannelInterfaceGrokImage) {
		return r.RunGrokImageTask(ctx, input)
	}
	if input.Config.InterfaceType == string(model.ChannelInterfaceVolcengineJiMengImage) {
		return r.RunVolcengineJiMengImageTask(ctx, input)
	}
	if model.IsVolcengineArkImageProtocol(model.ChannelInterfaceType(input.Config.InterfaceType)) {
		return r.RunVolcengineArkImageTask(ctx, input)
	}
	if input.Config.InterfaceType == string(model.ChannelInterfaceGeminiImage) {
		return r.RunGeminiImageTask(ctx, input)
	}
	var payload generation.ImageResponse
	if input.Mask != nil {
		// 蒙版编辑是强校验写路径：协议能力不明确时必须失败，不能静默退化为整图重绘。
		if strings.TrimSpace(input.Config.InterfaceType) != string(model.ChannelInterfaceOpenAIImage) {
			return nil, errors.New("当前渠道未声明 OpenAI Images 编辑协议，已拒绝可能忽略蒙版的整图重绘")
		}
		if len(input.ReferenceImages) == 0 {
			return nil, errors.New("蒙版编辑必须提供与蒙版同尺寸的源图片")
		}
	}
	var err error
	if len(input.ReferenceImages) > 0 || input.Mask != nil {
		err = r.postOpenAIImageForm(ctx, input, &payload)
	} else {
		err = r.postOpenAIImageJSON(ctx, input, &payload)
	}
	if err != nil {
		return nil, err
	}

	return r.ImageDataURLs(ctx, input.Config, payload)
}

func ValidateOpenAIImageInput(input generation.Input) error {
	if input.Mask != nil && len(input.ReferenceImages) == 0 {
		return errors.New("蒙版编辑必须提供与蒙版同尺寸的源图片")
	}
	raw := strings.TrimSpace(input.Config.Size)
	if raw == "" || raw == "auto" {
		return nil
	}
	size := generation.NormalizePixelSize(raw)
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

func (r *Runtime) postOpenAIImageForm(ctx context.Context, input generation.Input, payload *generation.ImageResponse) error {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	writeField(writer, "model", input.Config.Model)
	writeField(writer, "prompt", withSystemPrompt(input.Config, input.Prompt))
	writeField(writer, "n", "1")
	if responseFormat := generation.ConfiguredImageResponseFormat(input.ImageCapability); responseFormat != "" {
		writeField(writer, "response_format", responseFormat)
	}
	if generation.ImageParameterSupported(input.ImageCapability, "output_format") {
		writeField(writer, "output_format", "png")
	}
	if ImageTransparentBackgroundSupported(input.ImageCapability) && input.Config.TransparentBackground == "true" {
		writeField(writer, "background", "transparent")
	}
	if ImageQualitySupported(input.ImageCapability) && input.Config.Quality != "" && !strings.EqualFold(strings.TrimSpace(input.Config.Quality), "auto") {
		writeField(writer, "quality", provider.NormalizeImageQuality(input.Config.Quality))
	}
	if key, value := ImageSizeParameterWithTier(input.ImageCapability, input.Config.Size, input.Config.ImageResolution); value != "" {
		writeField(writer, key, value)
	}
	for _, image := range input.ReferenceImages {
		if err := writeMediaPart(writer, "image", image); err != nil {
			return err
		}
	}
	if input.Mask != nil {
		if err := writeMediaPart(writer, "mask", *input.Mask); err != nil {
			return err
		}
	}
	if err := writer.Close(); err != nil {
		return err
	}
	if err := r.PostForm(ctx, input.Config, "/images/edits", writer.FormDataContentType(), body, payload); err != nil {
		return err
	}

	return nil
}

func (r *Runtime) postOpenAIImageJSON(ctx context.Context, input generation.Input, payload *generation.ImageResponse) error {

	body := map[string]interface{}{
		"model":  input.Config.Model,
		"prompt": withSystemPrompt(input.Config, input.Prompt),
		"n":      1,
	}
	if responseFormat := generation.ConfiguredImageResponseFormat(input.ImageCapability); responseFormat != "" {
		body["response_format"] = responseFormat
	}
	if generation.ImageParameterSupported(input.ImageCapability, "output_format") {
		body["output_format"] = "png"
	}
	if ImageTransparentBackgroundSupported(input.ImageCapability) && input.Config.TransparentBackground == "true" {
		body["background"] = "transparent"
	}
	if ImageQualitySupported(input.ImageCapability) && input.Config.Quality != "" && !strings.EqualFold(strings.TrimSpace(input.Config.Quality), "auto") {
		body["quality"] = provider.NormalizeImageQuality(input.Config.Quality)
	}
	if key, value := ImageSizeParameterWithTier(input.ImageCapability, input.Config.Size, input.Config.ImageResolution); value != "" {
		body[key] = value
	}
	if err := r.PostJSON(ctx, input.Config, "/images/generations", body, payload); err != nil {
		return err
	}
	return nil
}
