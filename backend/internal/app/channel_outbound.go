package app

import (
	"net/http"
	"net/url"
	"time"
	"yingce/backend/internal/outbound"
)

// ValidateChannelOutboundURL keeps all provider channels on the server-side
// outbound policy. Local desktop endpoints are intentionally unsupported.
func (s *Service) ValidateChannelOutboundURL(rawURL string) (*url.URL, error) {
	return ValidateOutboundURL(rawURL)
}

// OutboundHTTPClientForChannel 返回渠道专用的出站 HTTP 客户端。
// proxyURL 非空时使用渠道级代理（socks5/socks5h/http/https），否则回退到全局客户端。
func (s *Service) OutboundHTTPClientForChannel(timeout time.Duration, _ *url.URL, proxyURL string) *http.Client {
	return OutboundHTTPClientWithProxy(timeout, proxyURL)
}

type OutboundHeader = outbound.OutboundHeader

const (
	CustomRelayHeadersHeader = outbound.CustomRelayHeadersHeader
	DefaultOutboundUserAgent = outbound.DefaultOutboundUserAgent
)

var (
	ValidateOutboundURL         = outbound.ValidateOutboundURLForAPI
	ValidateCustomRelayURL      = outbound.ValidateCustomRelayURLForAPI
	ValidateProxyURL            = outbound.ValidateProxyURLForAPI
	OutboundHTTPClient          = outbound.OutboundHTTPClient
	OutboundHTTPClientWithProxy = outbound.OutboundHTTPClientWithProxy
	ApplyDefaultOutboundHeaders = outbound.ApplyDefaultOutboundHeaders
	NormalizeOutboundHeaders    = outbound.NormalizeOutboundHeadersForAPI
	ApplyOutboundHeaders        = outbound.ApplyOutboundHeaders
	EncodeOutboundHeadersJSON   = outbound.EncodeOutboundHeadersJSONForAPI
	ParseOutboundHeadersJSON    = outbound.ParseOutboundHeadersJSONForAPI
	DecodeRelayOutboundHeaders  = outbound.DecodeRelayOutboundHeadersForAPI
	CustomRelayHTTPClient       = outbound.CustomRelayHTTPClient
	ValidateOutboundHost        = outbound.ValidateOutboundHostForAPI
	AllowedPrivateUpstreamHost  = outbound.AllowedPrivateUpstreamHost
)
