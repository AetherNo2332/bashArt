package assets

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
	"yingce/backend/internal/outbound"
)

// FetchProvider stages server-side media through the same ingest authority as
// browser output. Credentials are released only to the configured provider origin;
// the injected transport retains proxy, response limits, streaming and auditing.
func (i *MediaIngestor) FetchProvider(ctx context.Context, baseURL, rawURL string, headers http.Header, execute func(context.Context, *http.Request) ([]byte, string, error)) ([]byte, string, error) {
	if i == nil || execute == nil {
		return nil, "", errors.New("media ingestor unavailable")
	}
	if _, err := outbound.ValidateOutboundURLForAPI(rawURL); err != nil {
		return nil, "", err
	}
	base, baseErr := url.Parse(strings.TrimSpace(baseURL))
	target, targetErr := url.Parse(strings.TrimSpace(rawURL))
	authenticated := baseErr == nil && targetErr == nil && base.Scheme != "" && base.Host != "" && strings.EqualFold(base.Scheme, target.Scheme) && strings.EqualFold(base.Host, target.Host)
	plan := i.Plan(ctx, MediaCandidate{UpstreamURL: rawURL, RequiresHeaders: authenticated}, false, time.Now())
	if plan.Store == nil {
		return nil, "", errors.New("media ingest requires server staging")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	if authenticated {
		req.Header = headers.Clone()
	}
	return execute(ctx, req)
}

// ReadImage validates a staged legacy image before exposing inline bytes. The
// opener belongs to the task media owner, which owns checkpoints and temp files.
func (i *MediaIngestor) ReadImage(ctx context.Context, rawURL string, limit int64, open func() (io.ReadCloser, string, error)) ([]byte, string, error) {
	if i == nil || open == nil || limit <= 0 {
		return nil, "", errors.New("media ingestor unavailable")
	}
	if len(rawURL) > 16384 {
		return nil, "", errors.New("上游图片地址无效")
	}
	if _, err := outbound.ValidateOutboundURLForAPI(rawURL); err != nil {
		return nil, "", err
	}
	plan := i.Plan(ctx, MediaCandidate{UpstreamURL: rawURL}, false, time.Now())
	if plan.Store == nil {
		return nil, "", errors.New("media ingest requires server staging")
	}
	file, mimeType, err := open()
	if err != nil {
		return nil, "", err
	}
	if file == nil {
		return nil, "", errors.New("media staging returned no file")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, "", err
	}
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = http.DetectContentType(data)
	}
	mimeType, _, err = mime.ParseMediaType(mimeType)
	if err != nil || len(data) == 0 || int64(len(data)) > limit || strings.HasPrefix(http.DetectContentType(data), "text/") || !strings.HasPrefix(mimeType, "image/") {
		return nil, "", errors.New("上游图片结果不是有效的图片")
	}
	return data, mimeType, nil
}
