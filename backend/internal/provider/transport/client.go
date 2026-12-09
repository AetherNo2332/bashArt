package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/storage"
)

const HTTPTimeout = 5 * time.Minute
const MaxResponseBytes int64 = 64 << 20

// Client is the single HTTP boundary for provider JSON, streams and downloads.
type Client struct {
	Effects  generation.TransportEffects
	Ingestor *assets.MediaIngestor
}

func New(effects generation.TransportEffects) *Client { return &Client{Effects: effects} }
func (c *Client) Do(ctx context.Context, req *http.Request) ([]byte, string, error) {
	return c.DoWithConsumer(ctx, req, nil)
}
func (c *Client) DoWithConsumer(_ context.Context, req *http.Request, onChunk func(string, []byte)) ([]byte, string, error) {
	if c == nil || req == nil || req.URL == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	startedAt := time.Now()
	req, runtime, err := c.prepare(req)
	if runtime.release != nil {
		defer runtime.release()
	}
	if err != nil {
		c.recordRequest(req, startedAt, 0, nil, err)
		return nil, "", err
	}
	if _, err := outbound.ValidateOutboundURLForAPI(req.URL.String()); err != nil {
		c.recordRequest(req, startedAt, 0, nil, err)
		return nil, "", err
	}
	outbound.ApplyDefaultOutboundHeaders(req)
	client := outbound.OutboundHTTPClientWithProxy(runtime.requestTimeout, runtime.channelProxyURL)
	resp, err := client.Do(req)
	if err != nil {
		err = provider.ConnectionError(err)
		recordProviderChannelResult(req.Context(), runtime, false, err)
		c.recordRequest(req, startedAt, 0, nil, err)
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.ContentLength > runtime.responseLimit {
		err = ResponseTooLargeError(runtime.responseLimit)
		c.recordRequest(req, startedAt, resp.StatusCode, nil, err)
		return nil, "", err
	}
	mimeType := resp.Header.Get("Content-Type")
	data, err := readProviderResponseBody(resp.Body, runtime.responseLimit, mimeType, onChunk)
	if err != nil {
		c.recordRequest(req, startedAt, resp.StatusCode, data, err)
		return nil, "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		recordProviderChannelResult(req.Context(), runtime, resp.StatusCode >= 500, nil)
		httpErr := provider.HTTPError{StatusCode: resp.StatusCode, Status: resp.Status, Body: string(data), RetryAfter: provider.ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now())}
		c.recordRequest(req, startedAt, resp.StatusCode, data, httpErr)
		return nil, "", httpErr
	}
	c.recordRequest(req, startedAt, resp.StatusCode, data, nil)
	recordProviderChannelResult(req.Context(), runtime, false, nil)
	return data, mimeType, nil
}

type providerHTTPRuntime struct {
	effects                    generation.TransportEffects
	channelID, channelProxyURL string
	requestTimeout             time.Duration
	responseLimit              int64
	cacheManagement            bool
	release                    func()
}

func (c *Client) prepare(req *http.Request) (*http.Request, providerHTTPRuntime, error) {
	runtime := providerHTTPRuntime{requestTimeout: HTTPTimeout, responseLimit: MaxResponseBytes}
	if deadline, ok := req.Context().Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 {
			runtime.requestTimeout = remaining
		}
	}
	kind := generation.ExecutionRequestKind(req.Context())
	runtime.cacheManagement = kind == "cache-create" || kind == "cache-delete"
	metadata, effects, ok := generation.ExecutionFromContext(req.Context())
	if effects.SuppressTransportEffects {
		return req, runtime, nil
	}
	runtime.effects = c.Effects
	if effects.Transport != nil {
		runtime.effects = effects.Transport
	}
	if !ok && runtime.effects == nil {
		return req, runtime, nil
	}
	if missing(runtime.effects) {
		return req, runtime, generation.ErrExecutionUnavailable
	}
	runtime.channelID = metadata.ChannelID
	runtime.channelProxyURL = metadata.ProxyURL
	limit, err := runtime.effects.ResponseLimit(req.Context())
	if err != nil {
		return req, runtime, fmt.Errorf("读取生成资源限制失败：%w", err)
	}
	if limit <= 0 {
		return req, runtime, errors.New("生成资源读取上限无效")
	}
	runtime.responseLimit = limit
	if runtime.cacheManagement {
		return req, runtime, nil
	}
	open, err := runtime.effects.CircuitOpen(req.Context(), runtime.channelID)
	if err != nil {
		return req, runtime, fmt.Errorf("读取渠道熔断状态失败：%w", err)
	}
	if open {
		return req, runtime, provider.CircuitOpenError{}
	}
	slotID := runtime.channelID
	if slotID == "" {
		slotID = "custom:" + strings.ToLower(req.URL.Host)
	}
	release, limitSlots, err := runtime.effects.AcquireChannelSlot(req.Context(), runtime.channelID, slotID, runtime.requestTimeout+time.Minute)
	metadata.ConcurrencyLimit = limitSlots
	req = req.WithContext(generation.WithExecutionMetadata(req.Context(), metadata))
	runtime.release = release
	return req, runtime, err
}
func (c *Client) recordRequest(req *http.Request, started time.Time, status int, body []byte, err error) {
	metadata, effects, ok := generation.ExecutionFromContext(req.Context())
	if effects.SuppressTransportEffects {
		return
	}
	port := c.Effects
	if effects.Transport != nil {
		port = effects.Transport
	}
	if !ok || missing(port) {
		return
	}
	port.RecordRequest(req.Context(), metadata, generation.RequestObservation{Request: req, StartedAt: started, StatusCode: status, Body: body, Err: err})
}
func readProviderResponseBody(body io.Reader, limit int64, mimeType string, onChunk func(string, []byte)) ([]byte, error) {
	var buffered bytes.Buffer
	reader := io.LimitReader(body, limit+1)
	chunk := make([]byte, 32<<10)
	for {
		readCount, readErr := reader.Read(chunk)
		if readCount > 0 {
			if int64(buffered.Len()+readCount) > limit {
				return buffered.Bytes(), ResponseTooLargeError(limit)
			}
			_, _ = buffered.Write(chunk[:readCount])
			if onChunk != nil {
				onChunk(mimeType, chunk[:readCount])
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return buffered.Bytes(), provider.ConnectionError(readErr)
		}
	}
	if int64(buffered.Len()) > limit {
		return buffered.Bytes(), ResponseTooLargeError(limit)
	}
	return buffered.Bytes(), nil
}
func recordProviderChannelResult(ctx context.Context, runtime providerHTTPRuntime, failed bool, cause error) {
	if runtime.effects == nil || runtime.cacheManagement {
		return
	}
	if cause != nil {
		failed = !errors.Is(cause, context.Canceled)
	}
	_ = runtime.effects.RecordChannelResult(ctx, runtime.channelID, failed)
}

// ReadResponseBody is shared by streamed HTTP and bounded temporary downloads.
func ReadResponseBody(body io.Reader, limit int64, mimeType string, consume func(string, []byte)) ([]byte, error) {
	return readProviderResponseBody(body, limit, mimeType, consume)
}
func (c *Client) DownloadExternal(ctx context.Context, config generation.Config, rawURL string) ([]byte, string, error) {
	if c == nil || c.Ingestor == nil {
		return nil, "", generation.ErrExecutionUnavailable
	}
	credentials := &http.Request{Header: make(http.Header)}
	provider.ApplyAuth(credentials, config)
	outbound.ApplyOutboundHeaders(credentials, config.Headers)
	return c.Ingestor.FetchProvider(ctx, config.BaseURL, rawURL, credentials.Header, c.Do)
}
func (c *Client) DownloadBinary(ctx context.Context, config generation.Config, path string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, provider.APIURL(config.BaseURL, path), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return c.Do(ctx, req)
}
func ResponseTooLargeError(limit int64) error {
	return fmt.Errorf("上游响应超过 %s 限制", storage.FormatStorageLimit(limit))
}
