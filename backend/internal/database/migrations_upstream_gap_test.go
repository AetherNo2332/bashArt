package database

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

func channelWebsiteFixture(t *testing.T, name string) *gorm.DB {
	t.Helper()
	db := openStudioPortDB(t, name)
	if err := db.AutoMigrate(&model.ModelChannel{}); err != nil {
		t.Fatalf("migrate model_channels: %v", err)
	}
	return db
}

func seedChannel(t *testing.T, db *gorm.DB, channel model.ModelChannel) {
	t.Helper()
	if channel.Scope == "" {
		channel.Scope = model.ChannelScopeSystem
	}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatalf("seed channel %s: %v", channel.ID, err)
	}
}

// TestChannelWebsitesMigrationCreatesTables 覆盖空库建表与 website_id 列与索引。
func TestChannelWebsitesMigrationCreatesTables(t *testing.T) {
	db := channelWebsiteFixture(t, "websites-tables")
	if err := migrateChannelWebsites(db); err != nil {
		t.Fatalf("migrateChannelWebsites() error = %v", err)
	}
	for _, item := range []any{
		&model.ChannelWebsite{},
		&model.ChannelCatalogSnapshot{},
		&model.ChannelProtocolSelection{},
	} {
		if !db.Migrator().HasTable(item) {
			t.Fatalf("migration did not create table for %T", item)
		}
	}
	if !db.Migrator().HasColumn(&model.ModelChannel{}, "WebsiteID") {
		t.Fatal("migration did not add channels.website_id")
	}
	if !db.Migrator().HasIndex(&model.ModelChannel{}, "WebsiteID") {
		t.Fatal("migration did not index channels.website_id")
	}
	if !db.Migrator().HasIndex(&model.ChannelProtocolSelection{}, "idx_website_protocol_selection") {
		t.Fatal("protocol selection lookup index missing")
	}
}

// TestChannelWebsitesMigrationGroupsSharedUpstream 覆盖归并：同 BaseURL/格式/公共 Header 的
// 系统渠道应落到同一个站点；换协议格式或换代理都应另建站点。
func TestChannelWebsitesMigrationGroupsSharedUpstream(t *testing.T) {
	db := channelWebsiteFixture(t, "websites-grouping")
	seedChannel(t, db, model.ModelChannel{ID: "c1", Name: "A", BaseURL: "https://api.example.com", APIFormat: "openai", HeadersJSON: `[{"name":"anthropic-version","value":"2023-06-01"}]`})
	seedChannel(t, db, model.ModelChannel{ID: "c2", Name: "B", BaseURL: "https://API.example.com:443/", APIFormat: "openai", HeadersJSON: `[]`})
	seedChannel(t, db, model.ModelChannel{ID: "c3", Name: "C", BaseURL: "https://api.example.com", APIFormat: "anthropic"})
	seedChannel(t, db, model.ModelChannel{ID: "c4", Name: "D", BaseURL: "https://api.example.com", APIFormat: "openai", ProxyURL: "socks5://127.0.0.1:1080"})

	if err := migrateChannelWebsites(db); err != nil {
		t.Fatalf("migrateChannelWebsites() error = %v", err)
	}

	var websites []model.ChannelWebsite
	if err := db.Order("name").Find(&websites).Error; err != nil {
		t.Fatalf("read websites: %v", err)
	}
	// c1 与 c2：BaseURL 归一后相同（主机大小写、默认端口、尾斜杠），格式与公共 Header 相同 → 合并。
	// 注意 c1 的公共 Header 与 c2 的空 Header 不同，因此实际分成两个站点。
	if len(websites) != 4 {
		t.Fatalf("websites = %d, want 4 (format, proxy and headers each split)", len(websites))
	}
	for _, channel := range []string{"c1", "c2", "c3", "c4"} {
		var row model.ModelChannel
		if err := db.First(&row, "id = ?", channel).Error; err != nil {
			t.Fatalf("read channel %s: %v", channel, err)
		}
		if strings.TrimSpace(row.WebsiteID) == "" {
			t.Fatalf("channel %s was not attached to a website", channel)
		}
	}
}

// TestChannelWebsitesMigrationSharesIdenticalChannels 验证完全相同的上游配置确实合并成同一站点。
func TestChannelWebsitesMigrationSharesIdenticalChannels(t *testing.T) {
	db := channelWebsiteFixture(t, "websites-share")
	headers := `[{"name":"anthropic-version","value":"2023-06-01"}]`
	seedChannel(t, db, model.ModelChannel{ID: "c1", Name: "A", BaseURL: "https://api.example.com", APIFormat: "openai", HeadersJSON: headers})
	seedChannel(t, db, model.ModelChannel{ID: "c2", Name: "B", BaseURL: "https://API.example.com:443", APIFormat: "openai", HeadersJSON: headers})

	if err := migrateChannelWebsites(db); err != nil {
		t.Fatalf("migrateChannelWebsites() error = %v", err)
	}
	var count int64
	if err := db.Model(&model.ChannelWebsite{}).Count(&count).Error; err != nil {
		t.Fatalf("count websites: %v", err)
	}
	if count != 1 {
		t.Fatalf("websites = %d, want 1 (identical upstream config)", count)
	}
	var c1, c2 model.ModelChannel
	if err := db.First(&c1, "id = ?", "c1").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&c2, "id = ?", "c2").Error; err != nil {
		t.Fatal(err)
	}
	if c1.WebsiteID != c2.WebsiteID {
		t.Fatalf("channels split across websites: %q vs %q", c1.WebsiteID, c2.WebsiteID)
	}
}

// TestChannelWebsitesMigrationKeepsPrivateHeadersApart 验证任一私有 Header 会让渠道独占站点，
// 不去猜任意凭据 Header 之间的共同归属。
func TestChannelWebsitesMigrationKeepsPrivateHeadersApart(t *testing.T) {
	db := channelWebsiteFixture(t, "websites-private")
	seedChannel(t, db, model.ModelChannel{ID: "c1", Name: "A", BaseURL: "https://api.example.com", APIFormat: "openai", HeadersJSON: `[{"name":"X-Api-Key","value":"secret"}]`})
	seedChannel(t, db, model.ModelChannel{ID: "c2", Name: "B", BaseURL: "https://api.example.com", APIFormat: "openai", HeadersJSON: `[{"name":"X-Api-Key","value":"secret"}]`})

	if err := migrateChannelWebsites(db); err != nil {
		t.Fatalf("migrateChannelWebsites() error = %v", err)
	}
	var count int64
	if err := db.Model(&model.ChannelWebsite{}).Count(&count).Error; err != nil {
		t.Fatalf("count websites: %v", err)
	}
	if count != 2 {
		t.Fatalf("websites = %d, want 2 (private headers must not be merged)", count)
	}
	var websites []model.ChannelWebsite
	if err := db.Find(&websites).Error; err != nil {
		t.Fatal(err)
	}
	for _, website := range websites {
		if website.HeadersJSON != "[]" {
			t.Fatalf("private header leaked into website: %q", website.HeadersJSON)
		}
	}
}

// TestChannelWebsitesMigrationSkipsUserChannels 验证只回填系统渠道，用户自建渠道不动。
func TestChannelWebsitesMigrationSkipsUserChannels(t *testing.T) {
	db := channelWebsiteFixture(t, "websites-user")
	seedChannel(t, db, model.ModelChannel{ID: "u1", UserID: "user-1", Scope: model.ChannelScopeUser, Name: "mine", BaseURL: "https://mine.example.com", APIFormat: "openai"})
	if err := migrateChannelWebsites(db); err != nil {
		t.Fatalf("migrateChannelWebsites() error = %v", err)
	}
	var row model.ModelChannel
	if err := db.First(&row, "id = ?", "u1").Error; err != nil {
		t.Fatal(err)
	}
	if row.WebsiteID != "" {
		t.Fatalf("user channel got websiteId %q, want empty", row.WebsiteID)
	}
	var count int64
	if err := db.Model(&model.ChannelWebsite{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("websites = %d, want 0", count)
	}
}

// TestChannelWebsitesMigrationReentry 覆盖重复执行：不重复建表、不重复归并。
func TestChannelWebsitesMigrationReentry(t *testing.T) {
	db := channelWebsiteFixture(t, "websites-reentry")
	seedChannel(t, db, model.ModelChannel{ID: "c1", Name: "A", BaseURL: "https://api.example.com", APIFormat: "openai"})
	for attempt := 0; attempt < 2; attempt++ {
		if err := migrateChannelWebsites(db); err != nil {
			t.Fatalf("migrateChannelWebsites() attempt %d error = %v", attempt, err)
		}
	}
	var count int64
	if err := db.Model(&model.ChannelWebsite{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("websites = %d after reentry, want 1", count)
	}
}

// TestAPILogGenerationContentMigration 覆盖留档列：旧行为 NULL，重复执行幂等。
func TestAPILogGenerationContentMigration(t *testing.T) {
	db := openStudioPortDB(t, "api-log-content")
	if err := db.Exec("CREATE TABLE api_call_logs (id text primary key, request_body text)").Error; err != nil {
		t.Fatalf("create legacy api_call_logs: %v", err)
	}
	if err := db.Exec("INSERT INTO api_call_logs (id, request_body) VALUES (?, ?)", "log-1", "{}").Error; err != nil {
		t.Fatalf("seed log: %v", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := migrateAPILogGenerationContent(db); err != nil {
			t.Fatalf("migrateAPILogGenerationContent() attempt %d error = %v", attempt, err)
		}
	}
	if !db.Migrator().HasColumn(&model.ApiCallLog{}, "GenerationContentJSON") {
		t.Fatal("migration did not add generation_content_json")
	}
	var value any
	if err := db.Table("api_call_logs").Select("generation_content_json").Where("id = ?", "log-1").Row().Scan(&value); err != nil {
		t.Fatalf("read archived content: %v", err)
	}
	if value != nil {
		t.Fatalf("historical row content = %v, want NULL", value)
	}
}

// TestChannelWebsiteHelpers 直接校验归并所依赖的两个纯函数。
func TestChannelWebsiteHelpers(t *testing.T) {
	cases := map[string]string{
		"https://API.Example.com:443/":  "https://api.example.com/",
		"http://host.example.com:80/a":  "http://host.example.com/a",
		"https://host.example.com:8443": "https://host.example.com:8443",
		"  https://a.example.com/x?y=1": "https://a.example.com/x?y=1",
		"not a url":                     "not a url",
	}
	for input, want := range cases {
		if got := model.CanonicalWebsiteURL(input); got != want {
			t.Fatalf("CanonicalWebsiteURL(%q) = %q, want %q", input, got, want)
		}
	}
	if !model.IsWebsitePublicHeader("Anthropic-Version") {
		t.Fatal("anthropic-version must be public")
	}
	if model.IsWebsitePublicHeader("X-Api-Key") {
		t.Fatal("X-Api-Key must not be public")
	}
	if _, allPublic := model.WebsitePublicHeadersJSON(`[{"name":"X-Api-Key","value":"s"}]`); allPublic {
		t.Fatal("private header reported as public")
	}
	if public, allPublic := model.WebsitePublicHeadersJSON(""); public != "[]" || !allPublic {
		t.Fatalf("empty headers = (%q, %v), want (\"[]\", true)", public, allPublic)
	}
	if public, allPublic := model.WebsitePublicHeadersJSON("not json"); public != "[]" || allPublic {
		t.Fatalf("invalid json = (%q, %v), want (\"[]\", false)", public, allPublic)
	}
}

// TestSiteTrafficEventsMigration 覆盖站点流量表：只存匿名摘要，索引按服务端接收时刻。
func TestSiteTrafficEventsMigration(t *testing.T) {
	db := openStudioPortDB(t, "site-traffic")
	if err := db.AutoMigrate(&model.SiteTrafficEvent{}); err != nil {
		t.Fatalf("migrate site traffic: %v", err)
	}
	if !db.Migrator().HasIndex(&model.SiteTrafficEvent{}, "idx_site_traffic_received_at") {
		t.Fatal("received_at index missing")
	}
	if !db.Migrator().HasIndex(&model.SiteTrafficEvent{}, "idx_site_traffic_type_received_at") {
		t.Fatal("type+received_at index missing")
	}
	event := model.SiteTrafficEvent{
		ID: "evt-1", VisitorHash: "v", SessionHash: "s", ReceivedAtEpoch: 1_700_000_000,
		Type: "pageview", Page: "home", Action: "view",
	}
	if err := db.Create(&event).Error; err != nil {
		t.Fatalf("insert site traffic event: %v", err)
	}
}

// TestCreationConversationMigration 覆盖创作会话三表：主键都包含 user_id，
// 跨用户读取不能靠换参数绕过。
func TestCreationConversationMigration(t *testing.T) {
	db := openStudioPortDB(t, "creation-conversation")
	if err := txAutoMigrate(db); err != nil {
		t.Fatalf("migrate creation conversations: %v", err)
	}
	for _, item := range []any{
		&model.CreationConversation{},
		&model.CreationConversationMessage{},
		&model.CreationConversationResource{},
	} {
		if !db.Migrator().HasTable(item) {
			t.Fatalf("table missing for %T", item)
		}
	}
	if !db.Migrator().HasIndex(&model.CreationConversationResource{}, "idx_creation_conversation_resources_resource_id") {
		t.Fatal("resource lookup index missing")
	}
	conversation := model.CreationConversation{UserID: "u-1", ID: "conv-1", Title: "t"}
	if err := db.Create(&conversation).Error; err != nil {
		t.Fatalf("insert conversation: %v", err)
	}
	// 同一会话 ID 换个用户必须能共存，否则归属就被对话 ID 覆盖了。
	other := model.CreationConversation{UserID: "u-2", ID: "conv-1", Title: "t"}
	if err := db.Create(&other).Error; err != nil {
		t.Fatalf("second user conversation: %v", err)
	}
}

func txAutoMigrate(db *gorm.DB) error {
	return db.AutoMigrate(&model.CreationConversation{}, &model.CreationConversationMessage{}, &model.CreationConversationResource{})
}

// TestWechatOAuthColumns 覆盖三列补齐：历史行为空串。
func TestWechatOAuthColumns(t *testing.T) {
	db := openStudioPortDB(t, "wechat-oauth")
	if err := db.Exec("CREATE TABLE o_auth_states (id text primary key, provider text, accepted_terms integer)").Error; err != nil {
		t.Fatalf("create legacy o_auth_states: %v", err)
	}
	if err := db.Exec("INSERT INTO o_auth_states (id, provider) VALUES (?, ?)", "state-1", "wechat").Error; err != nil {
		t.Fatalf("seed state: %v", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := migrateWechatOAuth(db); err != nil {
			t.Fatalf("migrateWechatOAuth() attempt %d error = %v", attempt, err)
		}
	}
	for _, column := range []string{"Purpose", "ClientID", "ProfileJSON"} {
		if !db.Migrator().HasColumn(&model.OAuthState{}, column) {
			t.Fatalf("column %s missing", column)
		}
	}
	var purpose, clientID, profile sql.NullString
	if err := db.Table("o_auth_states").
		Select("purpose, client_id, profile_json").
		Where("id = ?", "state-1").
		Row().Scan(&purpose, &clientID, &profile); err != nil {
		t.Fatalf("read new columns: %v", err)
	}
	// 上游只加列不回填，历史行保持 NULL。
	if purpose.Valid || clientID.Valid || profile.Valid {
		t.Fatalf("historical row columns = (%v,%v,%v), want NULL", purpose, clientID, profile)
	}
}

// TestAgentMCPMigration 覆盖 MCP 三表与两个内置模板：模板可重复安装且不覆盖已有定义。
func TestAgentMCPMigration(t *testing.T) {
	db := openStudioPortDB(t, "mcp-tables")
	for attempt := 0; attempt < 2; attempt++ {
		if err := migrateAgentMCP(db); err != nil {
			t.Fatalf("migrateAgentMCP() attempt %d error = %v", attempt, err)
		}
	}
	for _, item := range []any{
		&model.MCPServerTemplate{},
		&model.MCPConnection{},
		&model.MCPToolExecution{},
	} {
		if !db.Migrator().HasTable(item) {
			t.Fatalf("table missing for %T", item)
		}
	}
	var count int64
	if err := db.Model(&model.MCPServerTemplate{}).Count(&count).Error; err != nil {
		t.Fatalf("count templates: %v", err)
	}
	if count != 2 {
		t.Fatalf("templates = %d after reentry, want 2", count)
	}
	var github model.MCPServerTemplate
	if err := db.First(&github, "id = ?", "builtin-github").Error; err != nil {
		t.Fatalf("read github template: %v", err)
	}
	if !github.Published {
		t.Fatal("builtin template must be published")
	}
	// 定义里只能出现参数占位符，不能内置真实令牌。
	if strings.Contains(github.Definition, "ghp_") || !strings.Contains(github.Definition, "{{token}}") {
		t.Fatalf("template definition = %q", github.Definition)
	}
}

// TestMCPTenantBoundariesResetsConnections 覆盖 v103 的重置语义：租户边界上线时
// 所有已有连接必须重新发现与授权，凭据与回执保留。
func TestMCPTenantBoundariesResetsConnections(t *testing.T) {
	db := openStudioPortDB(t, "mcp-boundaries")
	if err := migrateAgentMCP(db); err != nil {
		t.Fatalf("migrateAgentMCP() error = %v", err)
	}
	connection := model.MCPConnection{
		ID: "conn-1", UserID: "u-1", Scope: "personal", Name: "srv", Transport: "streamable_http",
		ServerURL: "https://mcp.example.com", ParametersCiphertext: "cipher",
		Enabled: true, ToolsJSON: `[{"name":"t"}]`, AllowedToolsJSON: `["t"]`,
		ToolPoliciesJSON: `{"t":"allow"}`, Revision: 1,
	}
	if err := db.Create(&connection).Error; err != nil {
		t.Fatalf("seed connection: %v", err)
	}
	if err := db.Create(&model.MCPToolExecution{
		ID: "ex-1", UserID: "u-1", RunID: "run-1", ConnectionID: "conn-1",
		Fingerprint: "f", Status: "completed", ResultJSON: `{"ok":true}`,
	}).Error; err != nil {
		t.Fatalf("seed execution: %v", err)
	}

	if err := migrateMCPTenantBoundaries(db); err != nil {
		t.Fatalf("migrateMCPTenantBoundaries() error = %v", err)
	}

	var after model.MCPConnection
	if err := db.First(&after, "id = ?", "conn-1").Error; err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if after.Enabled {
		t.Fatal("connection must be disabled until re-discovered")
	}
	if after.ToolsJSON != "[]" || after.AllowedToolsJSON != "[]" || after.ToolPoliciesJSON != "{}" {
		t.Fatalf("connection tools not cleared: %+v", after)
	}
	if after.Revision != 2 {
		t.Fatalf("revision = %d, want 2", after.Revision)
	}
	if after.ParametersCiphertext != "cipher" {
		t.Fatal("credentials must be preserved for reconciliation")
	}
	var executions int64
	if err := db.Model(&model.MCPToolExecution{}).Count(&executions).Error; err != nil {
		t.Fatal(err)
	}
	if executions != 1 {
		t.Fatalf("execution receipts = %d, want 1 (preserved)", executions)
	}
	var usage model.MCPStorageUsage
	if err := db.First(&usage, "user_id = ?", "u-1").Error; err != nil {
		t.Fatalf("read storage usage: %v", err)
	}
	if usage.Bytes <= 0 {
		t.Fatalf("storage usage = %d, want a positive byte estimate", usage.Bytes)
	}
}

// TestMCPStorageUsageBackfillIsIdempotent 验证用量回填不覆盖已有值。
func TestMCPStorageUsageBackfillIsIdempotent(t *testing.T) {
	db := openStudioPortDB(t, "mcp-usage")
	if err := migrateAgentMCP(db); err != nil {
		t.Fatalf("migrateAgentMCP() error = %v", err)
	}
	if err := db.Create(&model.MCPConnection{
		ID: "conn-1", UserID: "u-1", Scope: "platform", Name: "srv", Transport: "streamable_http",
		ServerURL: "https://mcp.example.com", ParametersCiphertext: "cipher",
	}).Error; err != nil {
		t.Fatalf("seed connection: %v", err)
	}
	if err := migrateMCPTenantBoundaries(db); err != nil {
		t.Fatalf("first migrate error = %v", err)
	}
	var first model.MCPStorageUsage
	if err := db.First(&first, "user_id = ?", "u-1").Error; err != nil {
		t.Fatal(err)
	}
	// 模拟真实用量被后续写入调整过；回填不得覆盖。
	if err := db.Model(&model.MCPStorageUsage{}).Where("user_id = ?", "u-1").Update("bytes", 999).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateMCPTenantBoundaries(db); err != nil {
		t.Fatalf("second migrate error = %v", err)
	}
	var second model.MCPStorageUsage
	if err := db.First(&second, "user_id = ?", "u-1").Error; err != nil {
		t.Fatal(err)
	}
	if second.Bytes != 999 {
		t.Fatalf("reentry overwrote usage to %d, want 999", second.Bytes)
	}
	// 平台连接固定开销 32 KiB，加各文本列字节数，必然不低于 32768。
	if first.Bytes < 32768 {
		t.Fatalf("platform connection base overhead missing: %d", first.Bytes)
	}
}

// TestDramaCastStylesImportMigration 覆盖画风与来源关联五列：
// 历史行归一到空串，同一来源角色只能对应一行。
func TestDramaCastStylesImportMigration(t *testing.T) {
	db := openStudioPortDB(t, "drama-cast-styles")
	if err := db.Exec("CREATE TABLE drama_casts (id text primary key, project_id text, name text)").Error; err != nil {
		t.Fatalf("create legacy drama_casts: %v", err)
	}
	if err := db.Exec("INSERT INTO drama_casts (id, project_id, name) VALUES (?, ?, ?)", "cast-1", "proj-1", "A").Error; err != nil {
		t.Fatalf("seed cast: %v", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := migrateDramaCastStylesImport(db); err != nil {
			t.Fatalf("migrateDramaCastStylesImport() attempt %d error = %v", attempt, err)
		}
	}
	for _, column := range []string{"ImageStyleID", "ImageStyleName", "ImageStylePrompt", "SourceProjectID", "SourceCastID"} {
		if !db.Migrator().HasColumn(&model.DramaCast{}, column) {
			t.Fatalf("column %s missing", column)
		}
	}
	if !db.Migrator().HasIndex(&model.DramaCast{}, "idx_drama_cast_source") {
		t.Fatal("source cast uniqueness index missing")
	}
	var styleID, sourceCast string
	if err := db.Table("drama_casts").Select("image_style_id, source_cast_id").Where("id = ?", "cast-1").
		Row().Scan(&styleID, &sourceCast); err != nil {
		t.Fatalf("read backfilled columns: %v", err)
	}
	if styleID != "" || sourceCast != "" {
		t.Fatalf("legacy row columns = (%q,%q), want empty", styleID, sourceCast)
	}
	// 同一项目下重复导入同一来源角色必须被唯一索引挡住。
	if err := db.Exec("INSERT INTO drama_casts (id, project_id, name, source_project_id, source_cast_id) VALUES (?,?,?,?,?)",
		"cast-2", "proj-1", "B", "src-proj", "src-cast").Error; err != nil {
		t.Fatalf("insert first imported cast: %v", err)
	}
	if err := db.Exec("INSERT INTO drama_casts (id, project_id, name, source_project_id, source_cast_id) VALUES (?,?,?,?,?)",
		"cast-3", "proj-1", "C", "src-proj", "src-cast").Error; err == nil {
		t.Fatal("duplicate source cast was accepted in the same project")
	}
	// 同一来源角色导入到**另一个作品**必须允许：唯一性是「按作品」的。
	if err := db.Exec("INSERT INTO drama_casts (id, project_id, name, source_project_id, source_cast_id) VALUES (?,?,?,?,?)",
		"cast-4", "proj-2", "D", "src-proj", "src-cast").Error; err != nil {
		t.Fatalf("same source cast rejected in a different project: %v", err)
	}
	// 索引必须是复合而非只按来源角色。
	indexes, err := db.Migrator().GetIndexes(&model.DramaCast{})
	if err != nil {
		t.Fatalf("read indexes: %v", err)
	}
	for _, index := range indexes {
		if index.Name() != "idx_drama_cast_source" {
			continue
		}
		unique, known := index.Unique()
		if !known || !unique || !sameColumnSet(index.Columns(), []string{"project_id", "source_cast_id"}) {
			t.Fatalf("index shape = (%v, %v, %v), want unique (project_id, source_cast_id)",
				known, unique, index.Columns())
		}
	}
}

// TestArkPrivateAssetBindingIdentityRebuildsWrongIndex 覆盖索引形态修正：
// 同名但非唯一的索引无法仲裁 ON CONFLICT，必须删掉重建。
func TestArkPrivateAssetBindingIdentityRebuildsWrongIndex(t *testing.T) {
	db := openStudioPortDB(t, "ark-binding-identity")
	// 旧形态：同名索引但只有一列且非唯一。
	if err := db.Exec("CREATE TABLE ark_private_asset_bindings (id text primary key, user_id text, resource_id text, project_name text)").Error; err != nil {
		t.Fatalf("create legacy table: %v", err)
	}
	if err := db.Exec("CREATE INDEX idx_ark_private_asset_binding_resource_project ON ark_private_asset_bindings (resource_id)").Error; err != nil {
		t.Fatalf("create legacy index: %v", err)
	}

	if err := migrateArkPrivateAssetBindingIdentity(db); err != nil {
		t.Fatalf("migrateArkPrivateAssetBindingIdentity() error = %v", err)
	}
	indexes, err := db.Migrator().GetIndexes(&model.ArkPrivateAssetBinding{})
	if err != nil {
		t.Fatalf("read indexes: %v", err)
	}
	var found bool
	for _, index := range indexes {
		if index.Name() != "idx_ark_private_asset_binding_resource_project" {
			continue
		}
		found = true
		unique, known := index.Unique()
		columns := index.Columns()
		if !known || !unique || len(columns) != 2 {
			t.Fatalf("index shape = (%v, %v, %v), want unique two-column", known, unique, columns)
		}
	}
	if !found {
		t.Fatal("binding identity index missing after migration")
	}
	// 重复执行稳定。
	if err := migrateArkPrivateAssetBindingIdentity(db); err != nil {
		t.Fatalf("second migrateArkPrivateAssetBindingIdentity() error = %v", err)
	}
}

// TestAgentStorageLimitsMigration 覆盖 Agent 存储用量表。
func TestAgentStorageLimitsMigration(t *testing.T) {
	db := openStudioPortDB(t, "agent-storage-limits")
	for attempt := 0; attempt < 2; attempt++ {
		if err := db.AutoMigrate(&model.AgentStorageUsage{}); err != nil {
			t.Fatalf("migrate AgentStorageUsage attempt %d error: %v", attempt, err)
		}
	}
	if err := db.Create(&model.AgentStorageUsage{UserID: "u-1", StoredBytes: 2048}).Error; err != nil {
		t.Fatalf("insert usage: %v", err)
	}
	var stored int64
	if err := db.Table("agent_storage_usages").Select("stored_bytes").Where("user_id = ?", "u-1").Scan(&stored).Error; err != nil {
		t.Fatalf("read usage: %v", err)
	}
	if stored != 2048 {
		t.Fatalf("stored bytes = %d, want 2048", stored)
	}
}

// TestImageUsageBillingMigration 覆盖图片用量计价列：三张表补列、历史行保持空/0、
// 重复执行幂等。
func TestImageUsageBillingMigration(t *testing.T) {
	db := openStudioPortDB(t, "image-usage-billing")
	for _, ddl := range []string{
		"CREATE TABLE channel_model_price_tiers (id text primary key)",
		"CREATE TABLE logical_models (id text primary key)",
		"CREATE TABLE billing_orders (id text primary key, amount_microcredits integer)",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("create legacy table: %v", err)
		}
	}
	if err := db.Exec("INSERT INTO billing_orders (id, amount_microcredits) VALUES (?, ?)", "order-1", 1_000_000).Error; err != nil {
		t.Fatalf("seed order: %v", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := migrateImageUsageBilling(db); err != nil {
			t.Fatalf("migrateImageUsageBilling() attempt %d error = %v", attempt, err)
		}
	}
	checks := []struct {
		entity  any
		columns []string
	}{
		{&model.ChannelModelPriceTier{}, []string{"ImagePricing", "CostImagePricing"}},
		{&model.BillingOrder{}, []string{"ImagePricing", "CostImagePricing", "ImageUsage", "ImageInputImages", "ImageMaxOutputImages"}},
		{&model.LogicalModel{}, []string{"ImagePricing"}},
	}
	for _, check := range checks {
		for _, column := range check.columns {
			if !db.Migrator().HasColumn(check.entity, column) {
				t.Fatalf("column %s missing on %T", column, check.entity)
			}
		}
	}
	// 历史订单：金额不变，图片口径为空/0，不做任何猜测性回填。
	var amount int64
	var imagePricing, costImagePricing, imageUsage any
	var inputImages, maxOutput int64
	if err := db.Table("billing_orders").
		Select("amount_microcredits, image_pricing, cost_image_pricing, image_usage, image_input_images, image_max_output_images").
		Where("id = ?", "order-1").
		Row().Scan(&amount, &imagePricing, &costImagePricing, &imageUsage, &inputImages, &maxOutput); err != nil {
		t.Fatalf("read order: %v", err)
	}
	if amount != 1_000_000 {
		t.Fatalf("amount changed to %d", amount)
	}
	if imagePricing != nil || costImagePricing != nil || imageUsage != nil {
		t.Fatalf("historical order got pricing values: (%v,%v,%v)", imagePricing, costImagePricing, imageUsage)
	}
	if inputImages != 0 || maxOutput != 0 {
		t.Fatalf("historical counts = (%d,%d), want 0", inputImages, maxOutput)
	}
}

// TestImagePricingRejectsMissingFields 覆盖严格解析：缺字段必须报错，
// 不能把缺失价格静默解析成 0（那等于明确免费）。
func TestImagePricingRejectsMissingFields(t *testing.T) {
	var pricing model.ImagePricing
	if err := json.Unmarshal([]byte(`{"freeInputImages":0,"outputTiers":[{"maxPixels":0,"unitPriceMicrocredits":10}]}`), &pricing); err == nil {
		t.Fatal("missing inputPriceMicrocredits was accepted")
	}
	if err := json.Unmarshal([]byte(`{"inputPriceMicrocredits":5,"freeInputImages":0,"outputTiers":[]}`), &pricing); err == nil {
		t.Fatal("empty output tiers were accepted")
	}
	if err := json.Unmarshal([]byte(`{"inputPriceMicrocredits":5,"freeInputImages":0,"outputTiers":[{"maxPixels":0}]}`), &pricing); err == nil {
		t.Fatal("tier missing unit price was accepted")
	}
	valid := `{"inputPriceMicrocredits":5,"freeInputImages":1,"outputTiers":[{"maxPixels":1048576,"unitPriceMicrocredits":10},{"maxPixels":0,"unitPriceMicrocredits":20}]}`
	if err := json.Unmarshal([]byte(valid), &pricing); err != nil {
		t.Fatalf("valid pricing rejected: %v", err)
	}
	if pricing.InputPriceMicrocredits != 5 || len(pricing.OutputTiers) != 2 {
		t.Fatalf("decoded pricing = %#v", pricing)
	}
}
