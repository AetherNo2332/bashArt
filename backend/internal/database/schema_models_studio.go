package database

import "yingce/backend/internal/model"

// studioPortModels 是 Studio 二开（v111–v117）与上游 v1.8.6 缺口（v118–v129）
// 新增的表。
//
// 它们不参与 v1 初始化：各自在自己的迁移里 AutoMigrate，升级边界保持可追溯。
// 但必须登记到 Models()，否则 SQLite→PostgreSQL 迁移工具的「复制清单 ↔ 当前模型」
// 一致性校验会漏掉这些表，搬迁时静默丢数据。
func studioPortModels() []any {
	return []any{
		// v111 会员
		&model.MembershipGrant{},
		&model.MembershipContent{},
		// v112 邀请码
		&model.Invitation{},
		&model.InvitationUse{},
		// v113/v114 邀请码计价与内容审核
		&model.ModerationCase{},
		&model.ModerationEvent{},
		// v115 供应商账单对账
		&model.SupplierBillReconciliation{},
		// v117 二开数据搬迁进度
		&model.StudioMigrationRun{},
		&model.StudioMigrationBatch{},
		// v118 渠道站点
		&model.ChannelWebsite{},
		&model.ChannelCatalogSnapshot{},
		&model.ChannelProtocolSelection{},
		// v120 站点访问记录
		&model.SiteTrafficEvent{},
		// v121 创作会话历史
		&model.CreationConversation{},
		&model.CreationConversationMessage{},
		&model.CreationConversationResource{},
		// v123/v124 MCP 接入与租户边界
		&model.MCPServerTemplate{},
		&model.MCPConnection{},
		&model.MCPToolExecution{},
		&model.MCPConnectionGrant{},
		&model.MCPStorageUsage{},
		// v127 Agent 存储限额
		&model.AgentStorageUsage{},
		// 官方素材库（独立账本 yingce_schema_migrations 维护）
		&model.OfficialAsset{},
		&model.OfficialAssetImport{},
		&model.OfficialAssetRecommendation{},
		// 二开独立账本本身也要能搬迁。
		&YingceSchemaMigration{},
	}
}
