package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/legacymedia"
)

type VideoRuntime struct {
	Client *Client
	Engine *generation.Engine
	Policy func() polling.Policy
}

func (r *VideoRuntime) Run(ctx context.Context, input generation.Input) (json.RawMessage, error) {
	if r == nil || r.Client == nil || r.Engine == nil || r.Policy == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	value, err := r.runVideoTaskWithPolicy(ctx, input, r.Policy())
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (r *VideoRuntime) RunWithPolicy(ctx context.Context, input generation.Input, policy polling.Policy) (json.RawMessage, error) {
	if r == nil || r.Client == nil || r.Engine == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	value, err := r.runVideoTaskWithPolicy(ctx, input, policy)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

type seedanceVideosRequest = provider.SeedanceVideosRequest
type seedanceAgentPlanRequest = provider.SeedanceAgentPlanRequest

func (r *VideoRuntime) runVideoTaskWithPolicy(ctx context.Context, input generation.Input, pollPolicy polling.Policy) (map[string]interface{}, error) {
	// 路由顺序是协议边界，不是“哪个请求先试”：官方声明式接口必须由已注册适配器执行，
	// 缺少适配器时直接失败，不能偷偷退回遗留手写协议；只有未声明为官方插件的旧渠道才继续走兼容分支。
	if strings.TrimSpace(input.Mode) == "" {
		input.Mode = "video"
	}
	// 已有官方声明式插件只走适配器：未注入 registry 时补官方包，显式空 registry 则报“插件未安装”。
	ctx = generation.EnsureOfficialProtocolAdapter(ctx, input.Config.InterfaceType)
	if adapter, ok := generation.DeclarativeProtocolAdapterForContext(ctx, input.Config.InterfaceType); ok {
		return r.Engine.RunProtocolAdapterTaskWithPolicy(ctx, input, adapter, pollPolicy)
	}
	if label, official := generation.OfficialDeclarativeVideoInterface(input.Config.InterfaceType); official {
		return nil, fmt.Errorf("%s 视频插件未安装", label)
	}
	if provider.IsArkPlanVideoConfig(input.Config) {
		return r.runSeedanceAgentPlanVideoTask(ctx, input, pollPolicy)
	}
	if provider.IsSeedanceVideoConfig(input.Config) {
		return r.runSeedanceVideosTask(ctx, input, pollPolicy)
	}
	if len(input.ReferenceVideos) > 0 || len(input.ReferenceAudios) > 0 {
		return nil, errors.New("OpenAI 风格视频接口不支持参考视频或参考音频，请切换到 Seedance / Agent Plan 渠道")
	}
	id := generation.ExecutionProviderRequestID(ctx)
	if id == "" {
		var err error
		id, err = r.createVideo(ctx, input)
		if err != nil {
			return nil, err
		}
	}
	return polling.Run(ctx, id, pollPolicy, func(ctx context.Context) (polling.Outcome, error) {
		var state map[string]interface{}
		if err := r.getJSON(ctx, input.Config, "/videos/"+id, &state); err != nil {
			return polling.Outcome{}, err
		}
		if data, ok := state["data"].(map[string]interface{}); ok {
			state = data
		}
		status := strings.ToLower(generation.StringField(state, "status"))
		if status == "completed" || status == "succeeded" || status == "success" || status == "done" {
			if videoURL := newAPIVideoResultURL(state); videoURL != "" {
				data, mimeType, err := polling.Download(ctx, id, pollPolicy, func(ctx context.Context) ([]byte, string, error) {
					return r.Client.DownloadExternal(generation.WithExecutionRequestKind(ctx, "download"), input.Config, videoURL)
				})
				if err != nil {
					return polling.Outcome{}, fmt.Errorf("视频结果下载失败（任务 %s）：%w", id, err)
				}
				mimeType = provider.NormalizedMediaMimeType(mimeType, data)
				return polling.Outcome{Done: true, Result: map[string]interface{}{"mode": "video", "video": map[string]interface{}{"dataUrl": generation.DataURL(mimeType, data), "mimeType": mimeType}}}, nil
			}
			data, mimeType, err := polling.Download(ctx, id, pollPolicy, func(ctx context.Context) ([]byte, string, error) {
				return r.Client.DownloadBinary(generation.WithExecutionRequestKind(ctx, "download"), input.Config, "/videos/"+id+"/content")
			})
			if err != nil {
				return polling.Outcome{}, err
			}
			return polling.Outcome{Done: true, Result: map[string]interface{}{"mode": "video", "video": map[string]interface{}{"dataUrl": generation.DataURL(mimeType, data), "mimeType": mimeType}}}, nil
		}
		if status == "failed" || status == "cancelled" {
			return polling.Outcome{}, errors.New("视频生成失败")
		}
		return polling.Outcome{}, nil
	})
}

func newAPIVideoResultURL(state map[string]interface{}) string {
	return nestedNewAPIVideoResultURL(state, false, 0)
}

func nestedNewAPIVideoResultURL(payload map[string]interface{}, allowResultURL bool, depth int) string {
	if depth < 2 {
		for _, key := range []string{"data", "result", "video"} {
			if nested, ok := payload[key].(map[string]interface{}); ok {
				if videoURL := nestedNewAPIVideoResultURL(nested, true, depth+1); videoURL != "" {
					return videoURL
				}
			}
		}
	}
	keys := []string{"video_url", "videoUrl", "url"}
	if allowResultURL {
		keys = append(keys, "result_url", "resultUrl")
	}
	for _, key := range keys {
		if videoURL := strings.TrimSpace(generation.StringField(payload, key)); provider.IsPublicMediaURL(videoURL) {
			return videoURL
		}
	}
	return ""
}

func grokVideoBody(input generation.Input) (map[string]interface{}, error) {
	seconds := kernel.DefaultString(input.Config.VideoSeconds, "6")
	duration, err := strconv.Atoi(seconds)
	if err != nil || duration <= 0 {
		duration = 6
	}
	body := map[string]interface{}{
		"model":    input.Config.Model,
		"prompt":   strings.TrimSpace(input.Prompt),
		"duration": duration,
		"seconds":  strconv.Itoa(duration),
	}
	if size := legacymedia.NormalizeVideoSize(input.Config.Size); size != "" {
		body["size"] = size
	}
	if ShouldSendNewAPIVideoImages(input) && len(input.ReferenceImages) > 0 {
		images := make([]string, 0, len(input.ReferenceImages))
		for _, image := range input.ReferenceImages {
			url, err := provider.OpenAIImageInputURL(image)
			if err != nil {
				return nil, err
			}
			images = append(images, url)
		}
		body["image"] = images[0]
		body["images"] = images
	}
	return body, nil
}

func (r *VideoRuntime) runSeedanceVideosTask(ctx context.Context, input generation.Input, pollPolicy polling.Policy) (map[string]interface{}, error) {
	// 恢复任务已有 provider ID 时只能继续查询，绝不能重新 create，否则会产生第二个计费任务。
	// create 成功后的 poll/download 任一失败都保留失败或结果未知语义，不降级成“成功但无内容”。
	id := generation.ExecutionProviderRequestID(ctx)
	var created map[string]interface{}
	if id == "" {
		body, err := SeedanceVideosRequestBody(input)
		if err != nil {
			return nil, err
		}
		if err := r.postJSON(ctx, input.Config, "/videos", body, &created); err != nil {
			return nil, err
		}
		if data, ok := created["data"].(map[string]interface{}); ok {
			created = data
		}
		extracted, err := kernel.FirstJSONString(created, "id", "task_id")
		if err != nil {
			return nil, fmt.Errorf("Seedance 接口任务 ID 无效：%w", err)
		}
		id = extracted
	}
	if id == "" {
		return nil, errors.New("Seedance 接口没有返回任务 ID")
	}
	return polling.Run(ctx, id, pollPolicy, func(ctx context.Context) (polling.Outcome, error) {
		var state map[string]interface{}
		if err := r.getJSON(ctx, input.Config, "/videos/"+id, &state); err != nil {
			return polling.Outcome{}, err
		}
		if data, ok := state["data"].(map[string]interface{}); ok {
			state = data
		}
		status := strings.ToLower(generation.StringField(state, "status"))
		if status == "completed" || status == "succeeded" {
			videoURL := generation.StringField(state, "video_url")
			if videoURL != "" {
				data, mimeType, err := polling.Download(ctx, id, pollPolicy, func(ctx context.Context) ([]byte, string, error) {
					return r.getExternalBinary(generation.WithExecutionRequestKind(ctx, "download"), videoURL)
				})
				if err != nil {
					return polling.Outcome{}, fmt.Errorf("视频结果下载失败：%w", err)
				}
				return polling.Outcome{Done: true, Result: map[string]interface{}{"mode": "video", "video": map[string]interface{}{"dataUrl": generation.DataURL(mimeType, data), "mimeType": mimeType}}}, nil
			}
			data, mimeType, err := polling.Download(ctx, id, pollPolicy, func(ctx context.Context) ([]byte, string, error) {
				return r.Client.DownloadBinary(generation.WithExecutionRequestKind(ctx, "download"), input.Config, "/videos/"+id+"/content")
			})
			if err != nil {
				return polling.Outcome{}, fmt.Errorf("Seedance 任务成功但未返回视频 URL，备用内容下载失败：%w", err)
			}
			return polling.Outcome{Done: true, Result: map[string]interface{}{"mode": "video", "video": map[string]interface{}{"dataUrl": generation.DataURL(mimeType, data), "mimeType": mimeType}}}, nil
		}
		if status == "failed" || status == "cancelled" || status == "expired" {
			return polling.Outcome{}, errors.New(kernel.DefaultString(seedanceErrorMessage(state), "Seedance 视频生成失败"))
		}
		return polling.Outcome{}, nil
	})
}

func (r *VideoRuntime) runSeedanceAgentPlanVideoTask(ctx context.Context, input generation.Input, pollPolicy polling.Policy) (map[string]interface{}, error) {
	providerName := "Seedance"
	if model.IsVolcengineArkVideoProtocol(model.ChannelInterfaceType(input.Config.InterfaceType)) {
		providerName = "火山方舟"
	}
	// Agent Plan 与 Videos API 使用相同的恢复合同：已有任务只查询，不重复创建。
	// 外部签名地址仍统一经过 doBinary 的 SSRF、状态码和响应大小检查。
	id := generation.ExecutionProviderRequestID(ctx)
	var created map[string]interface{}
	if id == "" {
		content, err := seedanceContent(input)
		if err != nil {
			return nil, err
		}
		if model.IsVolcengineArkVideoProtocol(model.ChannelInterfaceType(input.Config.InterfaceType)) {
			for _, item := range content {
				if item["type"] == "image_url" {
					item["role"] = "reference_image"
				}
			}
		}
		body := seedanceAgentPlanRequest{
			Model:      input.Config.Model,
			Content:    content,
			Ratio:      legacymedia.NormalizeSeedanceRatio(input.Config.Size),
			Resolution: legacymedia.NormalizeSeedanceResolution(input.Config.VQuality, input.Config.Model),
			Duration:   legacymedia.NormalizeSeedanceDuration(input.Config.VideoSeconds),
		}
		if videoCapabilitySupportsAudio(input) {
			value := generation.ParseBool(input.Config.VideoGenerateAudio, true)
			body.GenerateAudio = &value
		}
		if videoCapabilitySupportsWatermark(input) {
			value := generation.ParseBool(input.Config.VideoWatermark, false)
			body.Watermark = &value
		}
		if err := r.postJSON(ctx, input.Config, "/contents/generations/tasks", body, &created); err != nil {
			return nil, err
		}
		if data, ok := created["data"].(map[string]interface{}); ok {
			created = data
		}
		extracted, err := kernel.FirstJSONString(created, "id")
		if err != nil {
			return nil, fmt.Errorf("%s接口任务 ID 无效：%w", providerName, err)
		}
		id = extracted
	}
	if id == "" {
		return nil, fmt.Errorf("%s接口没有返回任务 ID", providerName)
	}
	return polling.Run(ctx, id, pollPolicy, func(ctx context.Context) (polling.Outcome, error) {
		var state map[string]interface{}
		if err := r.getJSON(ctx, input.Config, "/contents/generations/tasks/"+id, &state); err != nil {
			return polling.Outcome{}, err
		}
		if data, ok := state["data"].(map[string]interface{}); ok {
			state = data
		}
		status := strings.ToLower(strings.TrimSpace(generation.StringField(state, "status")))
		if status == "succeeded" {
			content, _ := state["content"].(map[string]interface{})
			videoURL := generation.StringField(content, "video_url")
			if videoURL == "" {
				return polling.Outcome{}, fmt.Errorf("%s任务成功但没有返回视频 URL", providerName)
			}
			data, mimeType, err := polling.Download(ctx, id, pollPolicy, func(ctx context.Context) ([]byte, string, error) {
				return r.getExternalBinary(generation.WithExecutionRequestKind(ctx, "download"), videoURL)
			})
			if err != nil {
				return polling.Outcome{}, fmt.Errorf("视频结果下载失败：%w", err)
			}
			return polling.Outcome{Done: true, Result: map[string]interface{}{"mode": "video", "video": map[string]interface{}{"dataUrl": generation.DataURL(mimeType, data), "mimeType": mimeType}}}, nil
		}
		if status == "failed" || status == "cancelled" || status == "expired" {
			return polling.Outcome{}, fmt.Errorf("%s视频生成失败", providerName)
		}
		return polling.Outcome{}, nil
	})
}

func (r *VideoRuntime) postJSON(ctx context.Context, config generation.Config, path string, body any, target any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("序列化上游请求失败：%w", err)
	}
	return r.postForm(ctx, config, path, "application/json", bytes.NewReader(data), target)
}
func (r *VideoRuntime) postForm(ctx context.Context, config generation.Config, path, kind string, body io.Reader, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.APIURL(config.BaseURL, path), body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	req.Header.Set("Content-Type", kind)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return decodeJSONResponse(r.Client, req, target)
}
func (r *VideoRuntime) getJSON(ctx context.Context, config generation.Config, path string, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, provider.APIURL(config.BaseURL, path), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return decodeJSONResponse(r.Client, req, target)
}
func (r *VideoRuntime) getExternalBinary(ctx context.Context, url string) ([]byte, string, error) {
	return r.Client.DownloadExternal(ctx, generation.Config{}, url)
}
func writeField(writer *multipart.Writer, key string, value string) {

	_ = writer.WriteField(key, value)

}
func writeMediaPart(writer *multipart.Writer, field string, media generation.Media) error {

	raw, mimeType, err := mediaBytes(media)

	if err != nil {

		return err

	}

	filename := providerMediaFilename(media, mimeType)

	header := make(textproto.MIMEHeader)

	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": field, "filename": filename}))

	header.Set("Content-Type", mimeType)

	part, err := writer.CreatePart(header)

	if err != nil {

		return err

	}

	_, err = part.Write(raw)

	return err

}
func providerMediaFilename(media generation.Media, mimeType string) string {

	return provider.ProviderMediaFilename(media.ID, mimeType)

}
func mediaBytes(media generation.Media) ([]byte, string, error) {

	value := media.DataURL

	if value == "" {

		value = media.URL

	}

	return provider.DecodeDataURLMedia(value, media.Type)

}

func (r *VideoRuntime) createVideo(ctx context.Context, input generation.Input) (string, error) {
	var created map[string]interface{}
	var id string
	if provider.IsGrokVideoConfig(input.Config) {
		requestBody, err := grokVideoBody(input)
		if err != nil {
			return "", err
		}
		if err := r.postJSON(ctx, input.Config, "/videos", requestBody, &created); err != nil {
			return "", err
		}
	} else {
		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		writeField(writer, "model", input.Config.Model)
		writeField(writer, "prompt", NewAPIVideoPromptText(input))
		writeField(writer, "seconds", kernel.DefaultString(input.Config.VideoSeconds, "6"))
		if size := legacymedia.NormalizeVideoSize(input.Config.Size); size != "" {
			writeField(writer, "size", size)
		}
		if resolution := generation.VideoResolutionNameRequest(input.VideoCapability, input.Config.VQuality); resolution != "" {
			writeField(writer, "resolution_name", resolution)
		}
		writeField(writer, "preset", "normal")
		if ShouldSendNewAPIVideoImages(input) {
			for _, image := range input.ReferenceImages {
				if err := writeMediaPart(writer, "input_reference[]", image); err != nil {
					return "", err
				}
			}
		}
		if err := writer.Close(); err != nil {
			return "", err
		}
		if err := r.postForm(ctx, input.Config, "/videos", writer.FormDataContentType(), body, &created); err != nil {
			return "", err
		}
	}
	if id == "" {
		extracted, err := kernel.FirstJSONString(created, "id", "request_id", "task_id")
		if err != nil {
			return "", fmt.Errorf("视频接口任务 ID 无效：%w", err)
		}
		id = extracted
	}
	if id == "" {
		if data, ok := created["data"].(map[string]interface{}); ok {
			extracted, err := kernel.FirstJSONString(data, "id", "request_id", "task_id")
			if err != nil {
				return "", fmt.Errorf("视频接口任务 ID 无效：%w", err)
			}
			id = extracted
		}
	}
	if id == "" {
		return "", errors.New("视频接口没有返回任务 ID")
	}

	return id, nil
}
