package model

import (
	"encoding/json"
	"net"
	"net/url"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ChannelWebsite 是渠道的管理边界：同一站点下的多个渠道共享 BaseURL 与公共 Headers，
// 生成请求仍然走 ModelChannel。它来自上游 v97 迁移，约定了「什么算同一家上游」。
type ChannelWebsite struct {
	ID          string         `json:"id" gorm:"primaryKey;size:36"`
	Scope       ChannelScope   `json:"-" gorm:"size:24;index"`
	Name        string         `json:"name" gorm:"size:80"`
	BaseURL     string         `json:"baseUrl"`
	APIFormat   string         `json:"apiFormat" gorm:"size:24"`
	ProxyURL    string         `json:"proxyUrl" gorm:"size:512"`
	HeadersJSON string         `json:"-" gorm:"type:text"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
	DeletedAt   gorm.DeletedAt `json:"-" gorm:"index"`
}

func (ChannelWebsite) TableName() string { return "channel_websites" }

// ChannelCatalogSnapshot 缓存一次站点模型目录读取，SourceDigest 用于判断是否需要重读。
type ChannelCatalogSnapshot struct {
	ChannelID    string    `json:"-" gorm:"primaryKey;size:36"`
	SourceDigest string    `json:"-" gorm:"size:64"`
	ModelsJSON   string    `json:"-" gorm:"type:text"`
	ReadAt       time.Time `json:"readAt"`
}

func (ChannelCatalogSnapshot) TableName() string { return "channel_catalog_snapshots" }

// ChannelProtocolSelection 记录管理员为某个站点模型能力选定的协议。
type ChannelProtocolSelection struct {
	ID               uint64    `json:"-" gorm:"primaryKey;autoIncrement"`
	WebsiteID        string    `json:"-" gorm:"size:36;index:idx_website_protocol_selection,priority:1"`
	ProviderModelKey string    `json:"-" gorm:"size:120;index:idx_website_protocol_selection,priority:2"`
	Capability       string    `json:"-" gorm:"size:32;index:idx_website_protocol_selection,priority:3"`
	Protocol         string    `json:"protocol" gorm:"size:64"`
	ChannelModelID   string    `json:"-" gorm:"size:36"`
	ActorID          string    `json:"-" gorm:"size:36"`
	SelectedAt       time.Time `json:"selectedAt"`
}

func (ChannelProtocolSelection) TableName() string { return "channel_protocol_selections" }

// IsWebsitePublicHeader 只允许确实承载格式/版本信息的 Header 跨 Key 边界。
// 名字看起来不像密钥的未知 Header 也一律视为私有。
func IsWebsitePublicHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "anthropic-version", "openai-beta":
		return true
	default:
		return false
	}
}

// WebsitePublicHeadersJSON 过滤出可公开的 Header，并报告是否全部可公开。
// 非法 JSON 视为空集合并报告不可公开，避免把解析失败的原文当成公共配置扩散。
func WebsitePublicHeadersJSON(raw string) (string, bool) {
	var headers []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	if strings.TrimSpace(raw) != "" && json.Unmarshal([]byte(raw), &headers) != nil {
		return "[]", false
	}
	public := headers[:0]
	allPublic := true
	for _, header := range headers {
		if IsWebsitePublicHeader(header.Name) {
			public = append(public, header)
		} else {
			allPublic = false
		}
	}
	if public == nil {
		return "[]", allPublic
	}
	encoded, _ := json.Marshal(public)
	return string(encoded), allPublic
}

// CanonicalWebsiteURL 归一 scheme 与 host（大小写、默认端口），保留路径、查询与租户标识。
func CanonicalWebsiteURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return strings.TrimSpace(raw)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		u.Host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		u.Host = "[" + host + "]"
	} else {
		u.Host = host
	}
	return u.String()
}
