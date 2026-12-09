package app

// 系统代理（/api/{channelId}/...）按模型协议做路径白名单和出站鉴权。
// 内置协议沿用宿主自己的合同；其余协议只认已安装插件的声明，不再按协议 ID 放行或拼请求头。

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/plugincenter"
	"yingce/backend/internal/providercatalog"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

// SystemProxyDeclaredPostPaths 返回已安装声明式插件的 POST create / agent 路径，
// 已去掉 /v1 等版本前缀，与浏览器发往系统代理的路径同一形态。协议未安装或不是声明式插件时返回 nil，
// 调用方据此拒绝内置合同以外的路径。
func (s *Service) SystemProxyDeclaredPostPaths(protocolID model.ChannelInterfaceType) []string {
	metadata, ok := s.protocolMetadata(string(protocolID))
	if !ok || metadata.Execution != "declarative" {
		return nil
	}
	paths := make([]string, 0, 2)
	for _, summary := range []string{metadata.Create, metadata.Agent} {
		method, path, found := strings.Cut(strings.TrimSpace(summary), " ")
		if !found || !strings.EqualFold(strings.TrimSpace(method), http.MethodPost) {
			continue
		}
		if normalized := systemProxyComparablePath(path); normalized != "" && !generation.ContainsCapabilityString(paths, normalized) {
			paths = append(paths, normalized)
		}
	}
	return paths
}

// systemProxyComparablePath 去掉声明路径开头的版本前缀和查询串。浏览器只发 /chat/completions 这类
// 协议路径，版本由 ChannelAPIURLForProtocol 按渠道 Base URL 补齐；带模板变量的路径保持原样，
// 因为系统代理不会替插件展开模板，这类路径不会和任何浏览器路径相等。
func systemProxyComparablePath(path string) string {
	path = strings.TrimSpace(path)
	if index := strings.IndexAny(path, "?#"); index >= 0 {
		path = path[:index]
	}
	if path == "" || !strings.HasPrefix(path, "/") {
		return ""
	}
	if prefix := requestAPIPathPrefix(path); prefix != "" {
		path = strings.TrimPrefix(path, path[:len(prefix)])
	}
	path = "/" + strings.Trim(path, "/")
	if path == "/" {
		return ""
	}
	return path
}

// ApplySystemProxyAuth 按插件声明的 auth 写出站鉴权（与声明式任务共用 applyProtocolAuth）；
// 协议没有安装声明式插件或插件未声明鉴权方式时，保留系统代理原有的内置写法。
func (s *Service) ApplySystemProxyAuth(req *http.Request, channel *model.ModelChannel, protocolID model.ChannelInterfaceType) error {
	if metadata, ok := s.protocolMetadata(string(protocolID)); ok && metadata.Execution == "declarative" && strings.TrimSpace(metadata.Auth.Type) != "" {
		config := providerConfig{APIKey: channel.APIKey, SecretKey: channel.SecretKey, APIFormat: channelAPIFormatForProtocol(channel.APIFormat, protocolID)}
		return applyProtocolAuth(req, config, metadata.Auth)
	}
	applySystemProxyBuiltinAuth(req, channel.APIKey, protocolID)
	return nil
}

func applySystemProxyBuiltinAuth(req *http.Request, apiKey string, protocolID model.ChannelInterfaceType) {
	switch protocolID {
	case model.ChannelInterfaceGeminiVeo, model.ChannelInterfaceGeminiImage:
		req.Header.Set("x-goog-api-key", apiKey)
	case model.ChannelInterfaceClaudeAPI:
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	default:
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
}

// SystemProxyChatCompletionPath 判断代理路径是不是 Chat Completions 请求，决定是否补 stream usage。
// 依据是实际转发的路径，而不是协议 ID：白名单已保证该路径属于模型协议的声明。
func SystemProxyChatCompletionPath(path string) bool {
	return protocol.TextWireForPath(path) == protocol.TextWireChatCompletion
}

// Model access captures one group snapshot for both visibility and pricing.
func (s *Service) modelAccess(access *userGroupAccess) *logicalmodel.Access {
	if access == nil {
		return nil
	}
	return &logicalmodel.Access{UserID: access.userID, AllowsChannel: access.allowsChannel, Pricing: access.pricing,
		ResolveSelection: func(raw json.RawMessage, kind, operation string) (json.RawMessage, error) {
			var input map[string]any
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.UseNumber()
			if err := decoder.Decode(&input); err != nil {
				return nil, err
			}
			var extra any
			if err := decoder.Decode(&extra); err != io.EOF {
				return nil, BadAuthRequest("任务输入格式无效")
			}
			input, err := s.resolveSystemChannelModelSelection(access, input, kind, operation)
			next, encodeErr := json.Marshal(input)
			if encodeErr != nil {
				return nil, encodeErr
			}
			return next, err
		}}
}
func (s *Service) ModelUserAccess(userID string) (*logicalmodel.Access, error) {
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	return s.modelAccess(access), nil
}
func (s *Service) ModelSystemAccess() (*logicalmodel.Access, error) {
	access, err := s.systemGroupAccess()
	if err != nil {
		return nil, err
	}
	return s.modelAccess(access), nil
}

// Capability normalization composes the shared generation policy with host registry/package I/O.
func NormalizeModelCapabilityConfig(capability, protocolID string, input *generation.ModelCapabilityConfig) (*generation.ModelCapabilityConfig, error) {
	return NormalizeModelCapabilityConfigForModel(capability, protocolID, "", input)
}
func NormalizeModelCapabilityConfigForModel(capability, protocolID, modelName string, input *generation.ModelCapabilityConfig, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	var registry *protocol.Registry
	if len(registries) > 0 {
		registry = registries[0]
	}
	return generation.NormalizeModelCapabilityConfigWith(capability, protocolID, modelName, input, generation.CapabilityNormalization{
		Registry: registry, NormalizeThinking: func(value *generation.TextThinkingConfig, id string, max int) (*generation.TextThinkingConfig, error) {
			return normalizeTextThinkingConfig(value, thinkingWireForProtocol(id, registry), max)
		}, NormalizeScreenSpec: normalizeAutoDLVideoScreenSpec,
	})
}
func normalizeAutoDLVideoScreenSpec(profile *generation.VideoCapabilityConfig, modelName string) (*generation.VideoCapabilityConfig, error) {
	dir, err := plugincenter.OfficialPluginPackageDir()
	if err != nil {
		return nil, kernel.BadAuthRequest("无法读取 AutoDL 工作流规格")
	}
	pkg, err := plugincenter.InspectOfficialPluginPackage(filepath.Join(dir, "autodl-comfyui.yingce-plugin"))
	if err != nil {
		return nil, kernel.BadAuthRequest("无法读取 AutoDL 工作流规格")
	}
	return generation.NormalizeAutoDLVideoScreenSpec(profile, modelName, pkg.Info.Manifest.Contributes.Workflows)
}
func normalizedChannelModelCapability(item *model.ChannelModel, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	var record *providercatalog.CapabilityRecord
	if item != nil {
		record = &providercatalog.CapabilityRecord{Capability: item.Capability, ConfigJSON: item.CapabilityConfigJSON, Protocol: string(item.Protocol), ProviderModelKey: item.ProviderModelKey, ModelKey: item.ModelKey}
	}
	return providercatalog.NormalizedChannelModelCapability(record, NormalizeModelCapabilityConfigForModel, registries...)
}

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

type ModelRequestIntent = logicalmodel.Intent
type RoutedModel = logicalmodel.RoutedModel
type CapabilitySpec = generation.CapabilitySpec
type LogicalModelQuote = logicalmodel.LogicalModelQuote
type QuoteReferenceVideo = logicalmodel.QuoteReferenceVideo
type ChannelModelQuoteRequest = logicalmodel.ChannelModelQuoteRequest
type ModelCatalogResponse = providercatalog.ModelCatalogResponse
type PublicLogicalModel = logicalmodel.PublicLogicalModel

func (s *Service) prepareChannelModelQuote(userID string, req logicalmodel.ChannelModelQuoteRequest) (*logicalmodel.PreparedChannelModelQuote, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	return s.ModelRuntime.PrepareChannelModelQuote(userID, req)
}

func (s *Service) SaveAdminLogicalModel(actor *model.User, id string, req logicalmodel.LogicalModelRequest) (*logicalmodel.AdminLogicalModel, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	raw, e := json.Marshal(req)
	if e != nil {
		return nil, e
	}
	raw, e = s.ModelRuntime.SaveAdminLogicalModelStateRaw(actor, id, raw, req.SourceChannelModelID)
	if e != nil {
		return nil, e
	}
	var v logicalmodel.AdminLogicalModel
	e = logicalmodel.DecodeStateJSON(raw, &v)
	return &v, e
}
func (s *Service) NormalizedChannelModelCapabilityRaw(raw json.RawMessage) (json.RawMessage, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	return s.ModelRuntime.NormalizedChannelModelCapabilityRaw(raw)
}
