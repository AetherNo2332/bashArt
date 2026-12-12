package assets

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"yingce/backend/internal/outbound"
)

// ProviderMediaSource contains only the credentials and routing facts needed to
// retrieve transient media. It never contains a task or application service.
type ProviderMediaSource struct {
	BaseURL, APIFormat, APIKey, ProxyURL string
	Headers                              []outbound.OutboundHeader
}
type StagedMedia struct{ Name, MIMEType string }
type MediaDownloadOptions struct {
	URL, Mode                     string
	Source                        ProviderMediaSource
	Limit                         int64
	MaximumDuration, StallTimeout time.Duration
	Allocate                      func(int64) (*os.File, error)
	Observe                       func(*http.Request, time.Time, int, error)
	StatusError                   func(int, string, time.Duration) error
}

var ErrMediaDownloadStalled = fmt.Errorf("结果下载长时间没有进度：%w", context.DeadlineExceeded)

// ProviderPlan applies the same credential isolation as the actual retrieval:
// a provider-origin URL requires headers and can never be browser-delivered.
func (i *MediaIngestor) ProviderPlan(ctx context.Context, source ProviderMediaSource, candidate MediaCandidate, browser bool, now time.Time) IngestDecision {
	candidate.RequiresHeaders = candidate.RequiresHeaders || providerMediaOrigin(source.BaseURL, candidate.UpstreamURL)
	return i.Plan(ctx, candidate, browser, now)
}
func providerMediaOrigin(baseURL, rawURL string) bool {
	base, e := url.Parse(strings.TrimSpace(baseURL))
	target, t := url.Parse(strings.TrimSpace(rawURL))
	if e != nil || t != nil || base.Scheme == "" || base.Host == "" || target.Scheme == "" || target.Host == "" {
		return false
	}
	return strings.EqualFold(base.Scheme, target.Scheme) && strings.EqualFold(base.Host, target.Host)
}
func applyMediaSource(req *http.Request, source ProviderMediaSource) {
	if !providerMediaOrigin(source.BaseURL, req.URL.String()) {
		return
	}
	switch source.APIFormat {
	case "claude":
		req.Header.Set("x-api-key", source.APIKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	case "gemini":
		req.Header.Set("x-goog-api-key", source.APIKey)
	default:
		req.Header.Set("Authorization", "Bearer "+source.APIKey)
	}
	outbound.ApplyOutboundHeaders(req, source.Headers)
}
func mediaTransferError(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); errors.Is(cause, ErrMediaDownloadStalled) {
		return cause
	}
	return err
}
func MediaDownloadLogError(err error) error {
	switch {
	case errors.Is(err, ErrMediaDownloadStalled):
		return errors.New("结果下载长时间没有进度")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("结果下载超时")
	default:
		return errors.New("结果下载失败")
	}
}
func observeMediaTransfer(o MediaDownloadOptions, req *http.Request, started time.Time, status int, cause error) {
	logged := req.Clone(req.Context())
	u := *req.URL
	u.Path, u.RawPath, u.RawQuery, u.Fragment = "/task-media", "", "", ""
	u.User = nil
	logged.URL = &u
	var safe error
	if cause != nil {
		safe = MediaDownloadLogError(cause)
	}
	o.Observe(logged, started, status, safe)
}

// Stage retrieves media through the ingest boundary into a host-reserved staging
// file. The allocator owns the disk budget; this owner validates transport,
// authentication scope, complete bytes and MIME before returning a durable file.
func (i *MediaIngestor) Stage(ctx context.Context, o MediaDownloadOptions) (result StagedMedia, err error) {
	if i == nil || o.Allocate == nil || o.Observe == nil || o.StatusError == nil || o.Limit <= 0 || o.MaximumDuration <= 0 || o.StallTimeout <= 0 {
		return result, errors.New("media download dependencies unavailable")
	}
	plan := i.ProviderPlan(ctx, o.Source, MediaCandidate{UpstreamURL: o.URL}, false, time.Now())
	if plan.Store == nil {
		return result, errors.New("media ingest requires server staging")
	}
	deadline, cancel := context.WithTimeout(ctx, o.MaximumDuration)
	defer cancel()
	transfer, cancelStalled := context.WithCancelCause(deadline)
	defer cancelStalled(nil)
	stall := time.AfterFunc(o.StallTimeout, func() { cancelStalled(ErrMediaDownloadStalled) })
	defer stall.Stop()
	req, err := http.NewRequestWithContext(transfer, http.MethodGet, o.URL, nil)
	if err != nil {
		return result, err
	}
	started, status := time.Now(), 0
	defer func() { observeMediaTransfer(o, req, started, status, err) }()
	if _, err = outbound.ValidateOutboundURLForAPI(o.URL); err != nil {
		return result, err
	}
	applyMediaSource(req, o.Source)
	outbound.ApplyDefaultOutboundHeaders(req)
	response, err := outbound.OutboundHTTPClientWithProxy(o.MaximumDuration, o.Source.ProxyURL).Do(req)
	if err != nil {
		return result, mediaTransferError(transfer, err)
	}
	defer response.Body.Close()
	status = response.StatusCode
	if status < 200 || status >= 300 {
		return result, o.StatusError(status, response.Status, mediaRetryAfter(response.Header.Get("Retry-After"), time.Now()))
	}
	return stageMediaResponse(transfer, o, response, stall)
}
func mediaRetryAfter(value string, now time.Time) time.Duration {
	if value == "" {
		return 0
	}
	if seconds, e := time.ParseDuration(value + "s"); e == nil && seconds > 0 {
		return seconds
	}
	if date, e := http.ParseTime(value); e == nil && date.After(now) {
		return date.Sub(now)
	}
	return 0
}

type mediaProgressReader struct {
	reader  io.Reader
	stall   *time.Timer
	timeout time.Duration
}

func (p mediaProgressReader) Read(buffer []byte) (int, error) {
	n, e := p.reader.Read(buffer)
	if n > 0 {
		p.stall.Reset(p.timeout)
	}
	return n, e
}
func stageMediaResponse(ctx context.Context, o MediaDownloadOptions, response *http.Response, stall *time.Timer) (result StagedMedia, err error) {
	limit := o.Limit
	if response.ContentLength > limit {
		return result, errors.New("生成文件超过大小限制")
	}
	if response.ContentLength > 0 {
		limit = response.ContentLength
	}
	file, err := o.Allocate(limit)
	if err != nil {
		return result, err
	}
	if file == nil {
		return result, errors.New("media staging allocator returned no file")
	}
	defer func() {
		_ = file.Close()
		if err != nil {
			_ = os.Remove(file.Name())
		}
	}()
	size, err := io.Copy(file, io.LimitReader(mediaProgressReader{response.Body, stall, o.StallTimeout}, limit+1))
	if err != nil {
		return result, mediaTransferError(ctx, err)
	}
	if size == 0 || size > limit {
		return result, errors.New("生成文件为空或超过大小限制")
	}
	if response.ContentLength >= 0 && size != response.ContentLength {
		return result, io.ErrUnexpectedEOF
	}
	if err = file.Truncate(size); err != nil {
		return result, err
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return result, err
	}
	head := make([]byte, min(size, 512))
	if _, err = io.ReadFull(file, head); err != nil {
		return result, err
	}
	mime, err := validateStagedMediaType(response.Header.Get("Content-Type"), head, o.Mode)
	if err != nil {
		return result, err
	}
	if err = file.Sync(); err != nil {
		return result, err
	}
	if err = file.Close(); err != nil {
		return result, err
	}
	return StagedMedia{Name: filepath.Base(file.Name()), MIMEType: mime}, nil
}

// Validate the declared/sniffed content type before a staged file is accepted.
// Container normalization belongs to content admission, not file lifecycle.
func validateStagedMediaType(declared string, head []byte, mode string) (string, error) {
	mime := strings.TrimSpace(strings.Split(declared, ";")[0])
	if mime == "" || mime == "application/octet-stream" {
		mime = strings.TrimSpace(strings.Split(http.DetectContentType(head), ";")[0])
		if mime == "" {
			mime = "application/octet-stream"
		}
	}
	if mode == "audio" && mime == "application/ogg" {
		mime = "audio/ogg"
	}
	if !strings.HasPrefix(mime, mode+"/") {
		return "", errors.New("上游返回的内容不是有效的" + mode + "媒体")
	}
	return mime, nil
}
