package database

import (
	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 上游缺口：MCP 接入（官方 v100）与租户边界（官方 v103），对应本仓库 v123 / v124。

// migrateAgentMCP 建立 MCP 目录模板、连接与调用回执三张表，并写入两个内置模板。
// 模板只是「可安装的配置」，不是预授权服务：连接必须自己配置、检测、授权工具后才能使用。
func migrateAgentMCP(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.MCPServerTemplate{}, &model.MCPConnection{}, &model.MCPToolExecution{}); err != nil {
		return err
	}
	for _, row := range builtinMCPServerTemplates() {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

// builtinMCPServerTemplates 是内置目录项。定义里只声明参数与请求头模板，
// 真正的令牌在连接侧加密保存，从不出现在模板里。
func builtinMCPServerTemplates() []model.MCPServerTemplate {
	return []model.MCPServerTemplate{
		{
			ID:        "builtin-github",
			Published: true,
			Definition: `{"name":"GitHub","description":"连接 GitHub 官方远端 MCP。请提供具备所需仓库权限的访问令牌，检测后选择允许工具。",` +
				`"homepage":"https://github.com/github/github-mcp-server","transport":"streamable_http",` +
				`"serverUrl":"https://api.githubcopilot.com/mcp/","headers":{"Authorization":"Bearer {{token}}"},` +
				`"parameters":[{"name":"token","label":"GitHub 访问令牌","description":"仅在服务端加密保存。令牌权限决定可访问的仓库。",` +
				`"type":"secret","required":true}],"published":true}`,
		},
		{
			ID:        "builtin-feishu",
			Published: true,
			Definition: `{"name":"飞书 MCP","description":"连接你部署的飞书官方 MCP HTTP 服务。应用凭证在 MCP 服务端配置；这里填写远端地址与网关令牌。` +
				`接收飞书消息和每日定时任务需另行配置。","homepage":"https://github.com/larksuite/lark-openapi-mcp",` +
				`"transport":"streamable_http","serverUrl":"","headers":{"Authorization":"Bearer {{token}}"},` +
				`"parameters":[{"name":"token","label":"MCP 网关访问令牌","description":"受保护的 MCP 服务所需访问令牌；无需认证的服务可留空。",` +
				`"type":"secret","required":false}],"published":true}`,
		},
	}
}

// migrateMCPTenantBoundaries 建立租户授权与存储用量表，并把已有连接**全部重置**：
// 旧安装没有租户授权，也没有受控的工具发现快照，因此要求每个连接重新发现与授权。
// 凭据与调用回执保留，供对账使用。最后按字节口径初始化各用户的存储用量。
func migrateMCPTenantBoundaries(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.MCPConnection{}, &model.MCPConnectionGrant{}, &model.MCPStorageUsage{}); err != nil {
		return err
	}
	if err := tx.Model(&model.MCPConnection{}).Where("1 = 1").Updates(map[string]any{
		"enabled": false, "tools_json": "[]", "tools_summary_json": "[]",
		"allowed_tools_json": "[]", "allowed_user_ids_json": "[]", "tool_policies_json": "{}",
		"last_test_at": nil, "revision": gorm.Expr("revision + 1"),
	}).Error; err != nil {
		return err
	}
	return tx.Exec(mcpStorageUsageBackfill(tx)).Error
}

// mcpStorageUsageBackfill 按上游口径计算每个用户已占用的字节数：
// 连接按作用域给固定开销（平台连接 32 KiB，个人 1 KiB）加各文本列字节数；
// 回执按 1 KiB 固定开销加结果列字节数，运行中的回执至少预留 48 KiB。
// 已有记录保留（ON CONFLICT DO NOTHING），重复执行不会覆盖真实用量。
func mcpStorageUsageBackfill(tx *gorm.DB) string {
	length := func(column string) string {
		if tx.Dialector.Name() == "postgres" {
			return "octet_length(COALESCE(" + column + ", ''))"
		}
		return "length(CAST(COALESCE(" + column + ", '') AS BLOB))"
	}
	connectionBytes := "CASE WHEN scope = 'platform' THEN 32768 ELSE 1024 END"
	for _, column := range []string{
		"parameters_ciphertext", "tools_json", "tools_summary_json",
		"allowed_tools_json", "allowed_user_ids_json", "tool_policies_json", "name", "server_url",
	} {
		connectionBytes += " + " + length(column)
	}
	resultBytes := length("result_json")
	receiptBytes := "1024 + CASE WHEN status = 'running' AND " + resultBytes + " < 49152 THEN 49152 ELSE " + resultBytes + " END"
	return "INSERT INTO mcp_storage_usages (user_id, bytes) " +
		"SELECT user_id, SUM(bytes) FROM (" +
		"SELECT user_id, " + connectionBytes + " AS bytes FROM mcp_connections UNION ALL " +
		"SELECT user_id, " + receiptBytes + " AS bytes FROM mcp_tool_executions" +
		") AS usage_rows GROUP BY user_id ON CONFLICT (user_id) DO NOTHING"
}
