package repository

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"yingce/backend/internal/model"
)

func mcpRepository(t *testing.T) *Repository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "mcp.db")+"?_journal_mode=WAL&_busy_timeout=5000"),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&model.User{}, &model.MCPServerTemplate{}, &model.MCPConnection{},
		&model.MCPConnectionGrant{}, &model.MCPStorageUsage{}, &model.MCPToolExecution{},
	); err != nil {
		t.Fatal(err)
	}
	// Windows 上不关闭连接会让 TempDir 清理失败，掩盖真正的断言结果。
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return New(db)
}

// mcpTestConnection 按应用层的真实形态构造连接：JSON 字段一律显式写默认值。
// 库里的 default '[]' 只在字段为空时生效，而配额增减是按内存里的值算的，
// 两边不对称会让「创建后删除」算出负余额。
func mcpTestConnection(id, userID, scope, templateID, name, serverURL string) *model.MCPConnection {
	return &model.MCPConnection{
		ID: id, UserID: userID, Scope: scope, TemplateID: templateID, Name: name,
		Transport: "http", ServerURL: serverURL, Enabled: true,
		ToolsJSON: "[]", ToolsSummaryJSON: "[]", AllowedToolsJSON: "[]",
		AllowedUserIDsJSON: "[]", ToolPoliciesJSON: "{}", Revision: 1,
	}
}

func TestMCPQuotaRejectsOversizedConnectionAndFreesOnDelete(t *testing.T) {
	repo := mcpRepository(t)
	// 超过 64 MB 的配置必须被拒，且不落库。
	huge := &model.MCPConnection{
		ID: "conn-huge", UserID: "user-1", Scope: "user", Name: "huge",
		Transport: "http", ServerURL: "https://example.com/mcp",
		ToolsJSON: strings.Repeat("x", int(MCPStorageLimitBytes)),
	}
	if err := repo.Transaction(func(tx *Repository) error {
		if err := tx.LockMCPQuota("user-1"); err != nil {
			return err
		}
		return tx.CreateMCPConnection(huge)
	}); !errors.Is(err, ErrMCPStorageQuota) {
		t.Fatalf("error = %v, want quota error", err)
	}

	small := mcpTestConnection("conn-1", "user-1", "user", "", "small", "https://example.com/mcp")
	if err := repo.Transaction(func(tx *Repository) error {
		if err := tx.LockMCPQuota("user-1"); err != nil {
			return err
		}
		return tx.CreateMCPConnection(small)
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	used, err := repo.MCPStoredBytes("user-1")
	if err != nil {
		t.Fatal(err)
	}
	if used <= 0 {
		t.Fatalf("stored bytes = %d, want positive", used)
	}

	if err := repo.DeleteMCPConnection("conn-1", "user-1", "user"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	after, err := repo.MCPStoredBytes("user-1")
	if err != nil {
		t.Fatal(err)
	}
	if after >= used {
		t.Fatalf("stored bytes after delete = %d, want less than %d", after, used)
	}
}

func TestMCPTemplateUpdateClearsInstalledParameters(t *testing.T) {
	repo := mcpRepository(t)
	template := &model.MCPServerTemplate{ID: "tpl-1", Definition: `{"name":"demo"}`, Published: true}
	if err := repo.CreateMCPTemplate(template); err != nil {
		t.Fatal(err)
	}
	connection := mcpTestConnection("conn-1", "user-1", "user", "tpl-1", "demo", "https://example.com/mcp")
	connection.ParametersCiphertext = "secret-cipher"
	connection.ToolsJSON = `[{"name":"a"}]`
	connection.ToolsSummaryJSON = `[{"name":"a"}]`
	connection.AllowedToolsJSON = `["a"]`
	connection.ToolPoliciesJSON = `{"a":"allow"}`
	if err := repo.Transaction(func(tx *Repository) error {
		if err := tx.LockMCPQuota("user-1"); err != nil {
			return err
		}
		return tx.CreateMCPConnection(connection)
	}); err != nil {
		t.Fatal(err)
	}

	// 改模板必须把已安装的密钥与探测结果一起清空，否则旧密钥会被当成新模板的公开文本。
	template.Definition = `{"name":"demo","version":2}`
	if err := repo.UpdateMCPTemplate(template); err != nil {
		t.Fatalf("update template: %v", err)
	}
	reloaded, err := repo.MCPConnection("conn-1")
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.ParametersCiphertext != "" || reloaded.ToolsJSON != "[]" || reloaded.Enabled {
		t.Fatalf("installed connection not cleared: %+v", reloaded)
	}
	if reloaded.Revision <= connection.Revision {
		t.Fatalf("revision = %d, want > %d", reloaded.Revision, connection.Revision)
	}
}

func TestMCPTemplateDeleteBlockedWhileInstalled(t *testing.T) {
	repo := mcpRepository(t)
	if err := repo.CreateMCPTemplate(&model.MCPServerTemplate{ID: "tpl-1", Definition: "{}"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Transaction(func(tx *Repository) error {
		if err := tx.LockMCPQuota("user-1"); err != nil {
			return err
		}
		return tx.CreateMCPConnection(mcpTestConnection("conn-1", "user-1", "user", "tpl-1", "demo", "https://example.com/mcp"))
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteMCPTemplate("tpl-1"); !errors.Is(err, ErrCreationConflict) {
		t.Fatalf("error = %v, want creation conflict", err)
	}
	if err := repo.DeleteMCPConnection("conn-1", "user-1", "user"); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteMCPTemplate("tpl-1"); err != nil {
		t.Fatalf("delete after uninstall: %v", err)
	}
}

func TestClaimMCPExecutionIsIdempotent(t *testing.T) {
	repo := mcpRepository(t)
	row := &model.MCPToolExecution{
		ID: "exec-1", UserID: "user-1", RunID: "run-1", ConnectionID: "conn-1",
		Fingerprint: "fp-1", Status: "running",
	}
	if err := repo.Transaction(func(tx *Repository) error {
		if err := tx.LockMCPQuota("user-1"); err != nil {
			return err
		}
		claimed, _, err := tx.ClaimMCPExecution(row)
		if err != nil || !claimed {
			t.Fatalf("first claim = %v, %v", claimed, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// 第二次抢占必须失败并返回已存在的回执：外部效果可能已经发生过。
	if err := repo.Transaction(func(tx *Repository) error {
		if err := tx.LockMCPQuota("user-1"); err != nil {
			return err
		}
		claimed, existing, err := tx.ClaimMCPExecution(&model.MCPToolExecution{
			ID: "exec-1", UserID: "user-1", RunID: "run-1", ConnectionID: "conn-1",
			Fingerprint: "fp-1", Status: "running",
		})
		if err != nil {
			return err
		}
		if claimed {
			t.Fatal("second claim succeeded")
		}
		if existing == nil || existing.Fingerprint != "fp-1" {
			t.Fatalf("existing receipt = %+v", existing)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestFinishMCPExecutionEnforcesReceiptLimits(t *testing.T) {
	repo := mcpRepository(t)
	if err := repo.Transaction(func(tx *Repository) error {
		if err := tx.LockMCPQuota("user-1"); err != nil {
			return err
		}
		_, _, err := tx.ClaimMCPExecution(&model.MCPToolExecution{
			ID: "exec-1", UserID: "user-1", RunID: "run-1", ConnectionID: "conn-1",
			Fingerprint: "fp-1", Status: "running",
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// 结果正文超过上限直接拒绝。
	if err := repo.FinishMCPExecution("exec-1", "user-1", "completed", strings.Repeat("y", MCPResultLimitBytes+1)); err == nil {
		t.Fatal("oversized receipt accepted")
	}
	if err := repo.FinishMCPExecution("exec-1", "user-1", "completed", `{"ok":true}`); err != nil {
		t.Fatalf("finish: %v", err)
	}
	// 已经是 completed，再结一次必须报「回执已变」。
	if err := repo.FinishMCPExecution("exec-1", "user-1", "completed", `{"ok":true}`); err == nil {
		t.Fatal("second finish accepted")
	}
}

func TestPruneMCPExecutionResultsKeepsFingerprint(t *testing.T) {
	repo := mcpRepository(t)
	if err := repo.Transaction(func(tx *Repository) error {
		if err := tx.LockMCPQuota("user-1"); err != nil {
			return err
		}
		_, _, err := tx.ClaimMCPExecution(&model.MCPToolExecution{
			ID: "exec-1", UserID: "user-1", RunID: "run-1", ConnectionID: "conn-1",
			Fingerprint: "fp-keep", Status: "running",
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishMCPExecution("exec-1", "user-1", "completed", `{"result":"body"}`); err != nil {
		t.Fatal(err)
	}
	before, err := repo.MCPStoredBytes("user-1")
	if err != nil {
		t.Fatal(err)
	}
	pruned, err := repo.PruneMCPExecutionResults(time.Now().Add(time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if pruned != 1 {
		t.Fatalf("pruned = %d, want 1", pruned)
	}
	row, err := repo.MCPExecution("exec-1", "user-1")
	if err != nil {
		t.Fatal(err)
	}
	// 正文清空、状态变 expired，但 id 与指纹保留，防止外部效果被重放。
	if row.ResultJSON != "" || row.Status != "expired" || row.Fingerprint != "fp-keep" {
		t.Fatalf("row = %+v", row)
	}
	after, err := repo.MCPStoredBytes("user-1")
	if err != nil {
		t.Fatal(err)
	}
	if after >= before {
		t.Fatalf("stored bytes after prune = %d, want less than %d", after, before)
	}
}

func TestMCPConnectionsVisibilityRespectsGrants(t *testing.T) {
	repo := mcpRepository(t)
	for _, row := range []*model.MCPConnection{
		mcpTestConnection("own", "user-1", "user", "", "own", "https://a.example/mcp"),
		mcpTestConnection("granted", "admin-1", "platform", "", "granted", "https://b.example/mcp"),
		mcpTestConnection("hidden", "admin-1", "platform", "", "hidden", "https://c.example/mcp"),
	} {
		if err := repo.Transaction(func(tx *Repository) error {
			if err := tx.LockMCPQuota(row.UserID); err != nil {
				return err
			}
			return tx.CreateMCPConnection(row)
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.ReplaceMCPConnectionGrants("granted", []string{"user-1"}); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.MCPConnections("user-1", false)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, row := range rows {
		seen[row.ID] = true
	}
	if !seen["own"] || !seen["granted"] {
		t.Fatalf("visible = %v, want own + granted", seen)
	}
	if seen["hidden"] {
		t.Fatal("未授权的平台连接对用户可见")
	}
}

func TestUpdateMCPConnectionRejectsStaleRevision(t *testing.T) {
	repo := mcpRepository(t)
	if err := repo.Transaction(func(tx *Repository) error {
		if err := tx.LockMCPQuota("user-1"); err != nil {
			return err
		}
		return tx.CreateMCPConnection(mcpTestConnection("conn-1", "user-1", "user", "", "demo", "https://example.com/mcp"))
	}); err != nil {
		t.Fatal(err)
	}
	row, err := repo.MCPConnection("conn-1")
	if err != nil {
		t.Fatal(err)
	}
	row.Name = "renamed"
	if err := repo.UpdateMCPConnection(row, 1); err != nil {
		t.Fatalf("update: %v", err)
	}
	// 用过期版本再写一次必须冲突。
	stale, err := repo.MCPConnection("conn-1")
	if err != nil {
		t.Fatal(err)
	}
	stale.Name = "again"
	if err := repo.UpdateMCPConnection(stale, 1); !errors.Is(err, ErrCreationConflict) {
		t.Fatalf("error = %v, want creation conflict", err)
	}
}
