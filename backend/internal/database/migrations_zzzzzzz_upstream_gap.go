package database

import (
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// 上游缺口迁移：world-model 已映射官方 v78–v93，但缺 v94–v105 共 12 项。
// 这些迁移接在二开扩展段之后，按官方顺序逐项落地，编号与名称一一可对照：
//
//	官方 v97  channel_websites              -> 本仓库 v118
//	官方 v98  api_log_generation_content    -> 本仓库 v119
//	官方 v99  site_traffic_events           -> 本仓库 v120
//	官方 v101 creation_conversation_history -> 本仓库 v121
//	官方 v102 wechat_oauth                  -> 本仓库 v122
//	官方 v100 agent_mcp_connections         -> 本仓库 v123
//	官方 v103 mcp_tenant_boundaries         -> 本仓库 v124
//
// 版本号只追加、不改写；checksum 沿用官方值，便于与官方账本做三元组对照。

const (
	channelWebsitesVersion         int64 = 118
	apiLogGenerationContentVersion int64 = 119
	siteTrafficEventsVersion       int64 = 120
	creationConversationVersion    int64 = 121
	wechatOAuthVersion             int64 = 122
	agentMCPConnectionsVersion     int64 = 123
	mcpTenantBoundariesVersion     int64 = 124
)

func init() {
	schemaMigrations = append(schemaMigrations, upstreamGapMigrations...)
}

var upstreamGapMigrations = []migration{
	{version: channelWebsitesVersion, name: "channel_websites", checksum: "sha256:channel-websites-v97-20261110", apply: migrateChannelWebsites},
	{version: apiLogGenerationContentVersion, name: "api_log_generation_content", checksum: "sha256:api-log-generation-content-v98", apply: migrateAPILogGenerationContent},
	{version: siteTrafficEventsVersion, name: "site_traffic_events", checksum: "sha256:site-traffic-events-v99-20261111", apply: func(tx *gorm.DB) error {
		return tx.AutoMigrate(&model.SiteTrafficEvent{})
	}},
	{version: creationConversationVersion, name: "creation_conversation_history", checksum: "sha256:creation-conversation-history-v101", apply: func(tx *gorm.DB) error {
		return tx.AutoMigrate(&model.CreationConversation{}, &model.CreationConversationMessage{}, &model.CreationConversationResource{})
	}},
	{version: wechatOAuthVersion, name: "wechat_oauth", checksum: "sha256:wechat-oauth-v102", apply: migrateWechatOAuth},
	{version: agentMCPConnectionsVersion, name: "agent_mcp_connections", checksum: "sha256:agent-mcp-connections-v100", apply: migrateAgentMCP},
	{version: mcpTenantBoundariesVersion, name: "mcp_tenant_boundaries", checksum: "sha256:mcp-tenant-boundaries-v103", apply: migrateMCPTenantBoundaries},
}

// migrateWechatOAuth 给 OAuth 状态补发起方与回调资料三列。表不存在时跳过；
// 历史行三列为 NULL，与「当时没有这些信息」一致；不做回填，不改写任何已有状态。
func migrateWechatOAuth(tx *gorm.DB) error {
	if !tx.Migrator().HasTable(&model.OAuthState{}) {
		return nil
	}
	for _, column := range []string{"Purpose", "ClientID", "ProfileJSON"} {
		if tx.Migrator().HasColumn(&model.OAuthState{}, column) {
			continue
		}
		if err := tx.Migrator().AddColumn(&model.OAuthState{}, column); err != nil {
			return err
		}
	}
	return nil
}

// migrateChannelWebsites 建立渠道站点、站点目录快照与协议选择三张表，给渠道补 website_id，
// 再按「作用域 + 规范化 BaseURL + 协议格式 + 代理 + 公共 Header」把现有系统渠道归并到站点。
//
// 归属判定沿用上游规则：任一 Header 不可公开时，该渠道独占一个站点——不去猜任意凭据 Header
// 之间的共同归属。回填只改 website_id，不动渠道配置版本与 ID。
func migrateChannelWebsites(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.ChannelWebsite{}, &model.ChannelCatalogSnapshot{}, &model.ChannelProtocolSelection{}); err != nil {
		return err
	}
	if !tx.Migrator().HasColumn(&model.ModelChannel{}, "WebsiteID") {
		if err := tx.Migrator().AddColumn(&model.ModelChannel{}, "WebsiteID"); err != nil {
			return err
		}
	}
	if !tx.Migrator().HasIndex(&model.ModelChannel{}, "WebsiteID") {
		if err := tx.Migrator().CreateIndex(&model.ModelChannel{}, "WebsiteID"); err != nil {
			return err
		}
	}

	var channels []model.ModelChannel
	if err := tx.Where("scope = ? AND (website_id = '' OR website_id IS NULL)", model.ChannelScopeSystem).
		Order("created_at, id").
		Find(&channels).Error; err != nil {
		return err
	}
	grouped := map[string]string{}
	for _, channel := range channels {
		public, allPublic := model.WebsitePublicHeadersJSON(channel.HeadersJSON)
		format := channel.APIFormat
		if format == "" {
			format = "openai"
		}
		keyBytes, _ := json.Marshal([]string{
			string(channel.Scope), model.CanonicalWebsiteURL(channel.BaseURL), format, channel.ProxyURL, public,
		})
		key := string(keyBytes)
		if !allPublic {
			key += "/" + channel.ID
		}
		websiteID := grouped[key]
		if websiteID == "" {
			name := channel.Name
			if strings.TrimSpace(name) == "" {
				name = channel.ID
			}
			website := model.ChannelWebsite{
				ID:          kernel.NewID(),
				Scope:       channel.Scope,
				Name:        name,
				BaseURL:     channel.BaseURL,
				APIFormat:   format,
				ProxyURL:    channel.ProxyURL,
				HeadersJSON: public,
			}
			if err := tx.Create(&website).Error; err != nil {
				return fmt.Errorf("创建渠道站点：%w", err)
			}
			websiteID = website.ID
			grouped[key] = websiteID
		}
		// UpdateColumn 有意保留渠道配置版本与 ID，只写归属。
		if err := tx.Model(&model.ModelChannel{}).
			Where("id = ?", channel.ID).
			UpdateColumn("website_id", websiteID).Error; err != nil {
			return err
		}
	}
	return nil
}

// migrateAPILogGenerationContent 给调用日志补生成内容留档列；表不存在时跳过。
// 历史行为 NULL，表示当时没有留档，不伪造内容。
func migrateAPILogGenerationContent(tx *gorm.DB) error {
	if !tx.Migrator().HasTable(&model.ApiCallLog{}) {
		return nil
	}
	if tx.Migrator().HasColumn(&model.ApiCallLog{}, "GenerationContentJSON") {
		return nil
	}
	return tx.Migrator().AddColumn(&model.ApiCallLog{}, "GenerationContentJSON")
}
