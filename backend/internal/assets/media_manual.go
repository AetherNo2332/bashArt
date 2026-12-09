package assets

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/storage"
)

type ManualVideoPayload struct {
	MIMEType string
	Data     []byte
}

// ReadManualVideo retains the admitted manual-import contract: no provider
// credentials, a three-minute bounded read and the configured exclusive limit.
// Its consumer persists through the configured resource writer. Checkpoint
// staging budgets and generated-storage fallback do not apply to manual import.
func (i *MediaIngestor) ReadManualVideo(ctx context.Context, rawURL string, maxBytes int64) (ManualVideoPayload, error) {
	if i == nil || maxBytes <= 0 {
		return ManualVideoPayload{}, errors.New("manual media ingest unavailable")
	}
	plan := i.ProviderPlan(ctx, ProviderMediaSource{}, MediaCandidate{UpstreamURL: rawURL}, false, time.Now())
	if plan.Store == nil {
		return ManualVideoPayload{}, errors.New("manual media ingest unavailable")
	}
	parsed, err := outbound.ValidateOutboundURLForAPI(rawURL)
	if err != nil {
		return ManualVideoPayload{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return ManualVideoPayload{}, err
	}
	response, err := outbound.OutboundHTTPClient(3 * time.Minute).Do(req)
	if err != nil {
		return ManualVideoPayload{}, manualVideoTransferError(err, "下载")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return ManualVideoPayload{}, kernel.WrapAppError(http.StatusBadGateway, fmt.Sprintf("远程资源下载失败：%s", response.Status), nil)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxBytes))
	if err != nil {
		return ManualVideoPayload{}, manualVideoTransferError(err, "读取")
	}
	if int64(len(data)) >= maxBytes {
		return ManualVideoPayload{}, kernel.BadAuthRequest(fmt.Sprintf("远程资源必须小于 %s", storage.FormatStorageLimit(maxBytes)))
	}
	mime := strings.TrimSpace(strings.Split(response.Header.Get("Content-Type"), ";")[0])
	if mime == "" || mime == "application/octet-stream" {
		mime = http.DetectContentType(data)
	}
	if !strings.HasPrefix(strings.ToLower(mime), "video/") {
		return ManualVideoPayload{}, kernel.BadAuthRequest("上游地址返回的不是视频文件")
	}
	return ManualVideoPayload{MIMEType: mime, Data: data}, nil
}

func manualVideoTransferError(err error, operation string) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return kernel.WrapAppError(http.StatusGatewayTimeout, "远程资源下载超时，请检查地址是否可访问或稍后重试", err)
	}
	return kernel.WrapAppError(http.StatusBadGateway, "远程资源"+operation+"失败，请检查地址是否可访问", err)
}
