package bootstrap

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
	"strings"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/transport"
)

type providerConfig = generation.Config
type imageResponse = generation.ImageResponse

func postGeminiJSON(ctx context.Context, config providerConfig, path string, body interface{}, target interface{}) error {
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, geminiVeoURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", config.APIKey)
	req.Header.Set("Content-Type", "application/json")
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return doJSON(req, target)
}
func getGeminiJSON(ctx context.Context, config providerConfig, path string, target interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, geminiVeoURL(config.BaseURL, path), nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", config.APIKey)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return doJSON(req, target)
}
func getGeminiBinary(ctx context.Context, config providerConfig, rawURL string) ([]byte, string, error) {
	client, err := providerTransportForContext(ctx)
	if err != nil {
		return nil, "", err
	}
	config.APIFormat = "gemini"
	return client.DownloadExternal(ctx, config, rawURL)
}
func geminiVeoURL(baseURL string, path string) string {
	return provider.GeminiURL(baseURL, path)
}
func postStreamingBinary(ctx context.Context, config providerConfig, path string, body interface{}, onChunk func(string, []byte)) ([]byte, string, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, "", fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.APIURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	provider.ApplyAuth(req, config)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return doBinaryWithConsumer(req, onChunk)
}
func postJSON(ctx context.Context, config providerConfig, path string, body interface{}, target interface{}) error {
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.APIURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return err
	}
	provider.ApplyAuth(req, config)
	req.Header.Set("Content-Type", "application/json")
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return doJSON(req, target)
}
func postForm(ctx context.Context, config providerConfig, path string, contentType string, body io.Reader, target interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.APIURL(config.BaseURL, path), body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	req.Header.Set("Content-Type", contentType)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return doJSON(req, target)
}
func getJSON(ctx context.Context, config providerConfig, path string, target interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, provider.APIURL(config.BaseURL, path), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return doJSON(req, target)
}
func postBinary(ctx context.Context, config providerConfig, path string, body interface{}) ([]byte, string, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, "", fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.APIURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	req.Header.Set("Content-Type", "application/json")
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return doBinary(req)
}
func getBinary(ctx context.Context, config providerConfig, path string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, provider.APIURL(config.BaseURL, path), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return doBinary(req)
}
func getExternalBinary(ctx context.Context, rawURL string) ([]byte, string, error) {
	client, err := providerTransportForContext(ctx)
	if err != nil {
		return nil, "", err
	}
	return client.DownloadExternal(ctx, generation.Config{}, rawURL)
}
func doJSON(req *http.Request, target interface{}) error {
	data, mimeType, err := doBinary(req)
	if err != nil {
		return err
	}
	if !strings.Contains(mimeType, "json") && !json.Valid(data) {
		return provider.ResponseDecodeError{Err: fmt.Errorf("接口返回非 JSON 内容：%s", mimeType)}
	}
	if err := json.Unmarshal(data, target); err != nil {
		return provider.ResponseDecodeError{Err: err}
	}
	if payload, ok := target.(*imageResponse); ok {
		if payload.Error != nil && payload.Error.Message != "" {
			return errors.New(provider.PayloadErrorMessage(payload.Error.Message))
		}
		if payload.Code != nil && *payload.Code != 0 {
			return errors.New(provider.PayloadErrorMessage(payload.Msg))
		}
	}
	if payload, ok := target.(*map[string]interface{}); ok {
		if _, rawMessage, failed := provider.PayloadBusinessFailure(*payload); failed {
			return generation.NewPayloadError(rawMessage, provider.PayloadErrorMessage(rawMessage))
		}
		if errValue, ok := (*payload)["error"].(map[string]interface{}); ok && generation.StringField(errValue, "message") != "" {
			rawMessage := generation.StringField(errValue, "message")
			return generation.NewPayloadError(rawMessage, provider.PayloadErrorMessage(rawMessage))
		}
	}
	return nil
}
func writeField(writer *multipart.Writer, key string, value string) {
	_ = writer.WriteField(key, value)
}
func writeMediaPart(writer *multipart.Writer, field string, media providerMedia) error {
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
func providerMediaFilename(media providerMedia, mimeType string) string {
	return provider.ProviderMediaFilename(media.ID, mimeType)
}
func mediaBytes(media providerMedia) ([]byte, string, error) {
	value := media.DataURL
	if value == "" {
		value = media.URL
	}
	return provider.DecodeDataURLMedia(value, media.Type)
}
func providerTransportForContext(ctx context.Context) (generation.Transport, error) {
	_, effects, ok := generation.ExecutionFromContext(ctx)
	if effects.SuppressTransportEffects {
		return standaloneTransport, nil
	}
	if effects.HTTP != nil {
		return effects.HTTP, nil
	}
	if ok {
		return nil, generation.ErrExecutionUnavailable
	}
	return standaloneTransport, nil
}

var standaloneTransport = &transport.Client{Ingestor: assets.NewMediaIngestor("", 0)}

func doBinary(req *http.Request) ([]byte, string, error) {
	if req == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	client, err := providerTransportForContext(req.Context())
	if err != nil {
		return nil, "", err
	}
	return client.Do(req.Context(), req)
}
func doBinaryWithConsumer(req *http.Request, consumer func(string, []byte)) ([]byte, string, error) {
	if req == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	client, err := providerTransportForContext(req.Context())
	if err != nil {
		return nil, "", err
	}
	return client.DoWithConsumer(req.Context(), req, consumer)
}
