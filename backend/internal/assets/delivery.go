package assets

import (
	"io"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type AccessPurpose string
type ResourceVariant string
type DeliveryMode string

const (
	PurposeDisplay         AccessPurpose   = "display"
	PurposeCopy            AccessPurpose   = "copy"
	PurposeDownload        AccessPurpose   = "download"
	PurposeProcess         AccessPurpose   = "browser-process"
	PurposeEcommerceExport AccessPurpose   = "ecommerce-export"
	PurposeProvider        AccessPurpose   = "provider-input"
	VariantOriginal        ResourceVariant = "original"
	VariantPlayback        ResourceVariant = "playback"
	// VariantThumbnail 是画布展示档位；缩略图未生成前回落原件，保证请求不会因变体失败而退回平台重定向。
	VariantThumbnail ResourceVariant = "thumbnail"
	DeliveryCDN      DeliveryMode    = "cdn"
	DeliveryOrigin   DeliveryMode    = "origin"
	DeliveryLocal    DeliveryMode    = "platform-local"
	DeliveryProxy    DeliveryMode    = "platform-proxy"
)

// AccessOptions separates client use intent from server-only authorization metadata.
type AccessOptions struct {
	Purpose      AccessPurpose   `json:"purpose"`
	Variant      ResourceVariant `json:"variant"`
	DownloadName string          `json:"downloadName,omitempty"`
	ExpiresAt    time.Time       `json:"-"`
	DescribeOnly bool            `json:"-"`
	Session      string          `json:"-"`
}

type AccessRequest struct {
	ResourceID string `json:"resourceId"`
	AccessOptions
}

type ResourceAccess struct {
	ResourceID       string          `json:"resourceId"`
	RequestedVariant ResourceVariant `json:"requestedVariant"`
	ActualVariant    ResourceVariant `json:"actualVariant"`
	URL              string          `json:"url"`
	Delivery         DeliveryMode    `json:"delivery"`
	IssuedAt         time.Time       `json:"issuedAt"`
	ExpiresAt        *time.Time      `json:"expiresAt"`
	RefreshAt        time.Time       `json:"refreshAt"`
	Revision         string          `json:"revision"`
	FallbackReason   string          `json:"fallbackReason,omitempty"`
}

type ResourceStream struct {
	Resource      *model.Resource
	Body          io.ReadCloser
	StatusCode    int
	ContentLength int64
	ContentRange  string
	AcceptRanges  string
}

type ResourceDelivery struct {
	Resource *model.Resource
	Stream   *ResourceStream
	Access   *ResourceAccess
}

// DeliveryStreamKind 表示投递是否需要由平台读取字节，以及读取哪个变体。
type DeliveryStreamKind string

const (
	StreamNone     DeliveryStreamKind = "none"
	StreamOriginal DeliveryStreamKind = "original"
	StreamPlayback DeliveryStreamKind = "playback"
)

// PlanDeliveryStream 是投递预处理的唯一判定：重定向/仅描述不占用服务器带宽，
// 其余由平台代理原文件或已就绪的播放变体。
func PlanDeliveryStream(access *ResourceAccess, describeOnly bool) DeliveryStreamKind {
	if access == nil || describeOnly || access.Delivery == DeliveryCDN || access.Delivery == DeliveryOrigin {
		return StreamNone
	}
	if access.ActualVariant == VariantPlayback {
		return StreamPlayback
	}
	return StreamOriginal
}

// ValidateAccessBatchSize 限制单批访问描述符数量，避免一次请求放大成无界签名。
func ValidateAccessBatchSize(count int) error {
	if count < 1 || count > 100 {
		return kernel.BadAuthRequest("每批资源访问请求须为 1–100 项")
	}
	return nil
}
