// Package studiomigration 负责把旧 Studio 数据库转换成目标结构。
//
// 当前只实现只读的来源探测（inspect）：账本形态、独立素材账本、版本与字段完整性。
// 未知或不完整的来源一律拒绝，并且不写任何数据。plan/import/verify 尚未实现，
// 调用方不得把 inspect 通过当成迁移完成。
package studiomigration

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"gorm.io/gorm"
)

// SourceKind 标识探测到的来源产品形态。
type SourceKind string

const (
	SourceKindUnknown    SourceKind = "unknown"
	SourceKindStudio     SourceKind = "studio"
	SourceKindWorldModel SourceKind = "world_model"
)

// 问题码用于程序化判断；报告和日志只引用码与说明，不含连接凭据或用户内容。
const (
	IssueMissingLedger       = "missing_ledger"
	IssueMissingYingceLedger = "missing_yingce_ledger"
	IssueUnexpectedMigration = "unexpected_migration"
	IssueIncompleteLedger    = "incomplete_ledger"
	IssueUnsupportedSource   = "unsupported_source"
)

// LedgerEntry 是一条迁移登记。
type LedgerEntry struct {
	Version  int64
	Name     string
	Checksum string
}

// Issue 描述一处让来源不可接受的发现。
type Issue struct {
	Code   string
	Detail string
}

// SourceReport 是只读探测结果。
type SourceReport struct {
	Kind          SourceKind
	MaxVersion    int64
	EntryCount    int
	YingcePresent bool
	YingceMax     int64
	YingceCount   int
	Issues        []Issue
	Secrets       SecretScan
}

// OK 表示来源形态被识别且没有阻断问题。
func (r SourceReport) OK() bool { return len(r.Issues) == 0 && r.Kind == SourceKindStudio }

// ErrUnsupportedSource 在来源无法安全转换时返回；调用方必须停止后续阶段。
var ErrUnsupportedSource = errors.New("studiomigration: unsupported source")

// studioSignature 是 Studio 交付独有的账本指纹：v72-v75 是二开迁移，v82 是
// 供应商对账，v110 是 Studio 整体后移后的最后一项。world-model 在同样版本上的
// 名字完全不同，因此不能用版本号判断来源。
var studioSignature = map[int64]string{
	72:  "studio_membership",
	73:  "studio_invitations",
	74:  "studio_special_invited_pricing",
	75:  "studio_content_moderation",
	82:  "supplier_bill_reconciliation",
	110: "image_usage_billing",
}

// worldModelSignature 是目标分支的账本指纹：fork 迁移占 v72 与 v78，上游 v78-v93
// 被映射到 v86-v101，v110 是 fork 的唤醒通知迁移。
var worldModelSignature = map[int64]string{
	72:  "referral_center",
	86:  "drama_cast_voice_looks",
	110: "agent_wake_notification",
}

// yingceExpected 是独立素材账本的 4 项；Studio 与官方 v1.8.6 都带这张表。
var yingceExpected = map[int64]string{
	1: "official_assets",
	2: "official_asset_recommendations",
	3: "official_character_snapshots",
	4: "official_recommendation_consent",
}

// Inspect 只读检查来源库。它不改任何表，也不依赖调用方先做迁移。
func Inspect(db *gorm.DB) (SourceReport, error) {
	report := SourceReport{Kind: SourceKindUnknown}
	entries, err := readLedger(db, "schema_migrations")
	if err != nil {
		return report, err
	}
	if entries == nil {
		report.Issues = append(report.Issues, Issue{
			Code:   IssueMissingLedger,
			Detail: "schema_migrations is missing; the database is not a known canvas deployment",
		})
		return report, fmt.Errorf("%w: %s", ErrUnsupportedSource, IssueMissingLedger)
	}
	report.EntryCount = len(entries)
	report.MaxVersion = maxVersion(entries)
	report.Kind = detectKind(entries)

	switch report.Kind {
	case SourceKindUnknown:
		report.Issues = append(report.Issues, Issue{
			Code:   IssueUnsupportedSource,
			Detail: "ledger signature matches neither the Studio delivery nor the world-model branch",
		})
	case SourceKindWorldModel:
		// 结构上可识别，但不是本次迁移的来源；调用方需要显式拒绝。
		report.Issues = append(report.Issues, Issue{
			Code:   IssueUnsupportedSource,
			Detail: "source already looks like a world-model database, nothing to import",
		})
	case SourceKindStudio:
		report.Issues = append(report.Issues, studioLedgerIssues(entries)...)
	}

	yingce, err := readLedger(db, "yingce_schema_migrations")
	if err != nil {
		return report, err
	}
	if yingce == nil {
		report.YingcePresent = false
		if report.Kind == SourceKindStudio {
			report.Issues = append(report.Issues, Issue{
				Code:   IssueMissingYingceLedger,
				Detail: "yingce_schema_migrations is missing; official asset and character data cannot be attributed",
			})
		}
	} else {
		report.YingcePresent = true
		report.YingceCount = len(yingce)
		report.YingceMax = maxVersion(yingce)
		if report.Kind == SourceKindStudio {
			report.Issues = append(report.Issues, yingceLedgerIssues(yingce)...)
		}
	}

	// 密钥不随迁移走：这里只统计有多少字段依赖它，让执行者在上线前发现缺口。
	// 统计失败不影响 inspect 结论（它是提示而不是阻断），但会在报告里留空。
	if secrets, err := scanEncryptedSecrets(db); err == nil {
		report.Secrets = secrets
	}

	if len(report.Issues) > 0 {
		return report, fmt.Errorf("%w: %d issue(s)", ErrUnsupportedSource, len(report.Issues))
	}
	return report, nil
}

// scanEncryptedSecrets 统计以 enc:v1: 前缀保存的配置与渠道密钥数量。
//
// 只做 count，不读取内容：迁移工具不搬运 `.settings-key`，因此这些值在目标端
// 只能用新密钥解出噪声。执行者必须自行复制源密钥文件，否则邮件、渠道、OAuth
// 等依赖密钥的能力会在目标端报"不可用"。
func scanEncryptedSecrets(db *gorm.DB) (SecretScan, error) {
	scan := SecretScan{
		KeyFileCopied: false,
		Note:          "加密字段需要源站的 .settings-key 才能在目标端解密；工具不搬运密钥，请手动同步",
	}
	if db.Migrator().HasTable("system_settings") {
		var count int64
		if err := db.Table("system_settings").
			Where("value_json LIKE ?", "%enc:v1:%").
			Count(&count).Error; err != nil {
			return scan, err
		}
		scan.Settings = int(count)
	}
	if db.Migrator().HasTable("model_channels") {
		var count int64
		if err := db.Table("model_channels").
			Where("api_key LIKE ? OR secret_key LIKE ?", "enc:v1:%", "enc:v1:%").
			Where("deleted_at IS NULL").
			Count(&count).Error; err != nil {
			return scan, err
		}
		scan.Channels = int(count)
	}
	return scan, nil
}

// RequireStudioSource 是 import 阶段的前置断言：只有带完整二开指纹的来源才可写入。
func RequireStudioSource(report SourceReport) error {
	if report.Kind != SourceKindStudio {
		return fmt.Errorf("%w: source kind is %q", ErrUnsupportedSource, report.Kind)
	}
	if len(report.Issues) > 0 {
		return fmt.Errorf("%w: %d issue(s)", ErrUnsupportedSource, len(report.Issues))
	}
	return nil
}

func studioLedgerIssues(entries map[int64]LedgerEntry) []Issue {
	var issues []Issue
	versions := sortedVersions(entries)
	for _, version := range versions {
		want, known := studioSignature[version]
		if !known {
			continue
		}
		if got := entries[version].Name; got != want {
			issues = append(issues, Issue{
				Code:   IssueUnexpectedMigration,
				Detail: fmt.Sprintf("v%d is %q, Studio expects %q", version, got, want),
			})
		}
	}
	for version, want := range studioSignature {
		if _, ok := entries[version]; !ok {
			issues = append(issues, Issue{
				Code:   IssueIncompleteLedger,
				Detail: fmt.Sprintf("v%d (%s) is missing", version, want),
			})
		}
	}
	if got, want := maxVersion(entries), int64(110); got != want {
		issues = append(issues, Issue{
			Code:   IssueIncompleteLedger,
			Detail: fmt.Sprintf("highest migration version is %d, Studio expects %d", got, want),
		})
	}
	sortIssues(issues)
	return issues
}

func sortedVersions(entries map[int64]LedgerEntry) []int64 {
	versions := make([]int64, 0, len(entries))
	for version := range entries {
		versions = append(versions, version)
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i] < versions[j] })
	return versions
}

func yingceLedgerIssues(entries map[int64]LedgerEntry) []Issue {
	var issues []Issue
	for version, want := range yingceExpected {
		entry, ok := entries[version]
		if !ok {
			issues = append(issues, Issue{
				Code:   IssueIncompleteLedger,
				Detail: fmt.Sprintf("yingce v%d (%s) is missing", version, want),
			})
			continue
		}
		if entry.Name != want {
			issues = append(issues, Issue{
				Code:   IssueUnexpectedMigration,
				Detail: fmt.Sprintf("yingce v%d is %q, expects %q", version, entry.Name, want),
			})
		}
	}
	sortIssues(issues)
	return issues
}

func sortIssues(issues []Issue) {
	sort.Slice(issues, func(i, j int) bool {
		if issues[i].Code != issues[j].Code {
			return issues[i].Code < issues[j].Code
		}
		return issues[i].Detail < issues[j].Detail
	})
}

// readLedger 读取一张迁移账本；表不存在时返回 nil, nil，交由调用方判定。
func readLedger(db *gorm.DB, table string) (map[int64]LedgerEntry, error) {
	if !db.Migrator().HasTable(table) {
		return nil, nil
	}
	var rows []LedgerEntry
	if err := db.Table(table).
		Select("version, name, checksum").
		Order("version").
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("read %s: %w", table, err)
	}
	entries := make(map[int64]LedgerEntry, len(rows))
	for _, row := range rows {
		entries[row.Version] = row
	}
	return entries, nil
}

func maxVersion(entries map[int64]LedgerEntry) int64 {
	var max int64
	for version := range entries {
		if version > max {
			max = version
		}
	}
	return max
}

// detectKind 只认指纹，不认版本号：两侧最大版本都可能是 110。
// Studio 指纹命中多数即按 Studio 处理，让后续逐项检查给出精确诊断（例如某一项
// 名字不符或版本不全），而不是笼统报「未知来源」。
func detectKind(entries map[int64]LedgerEntry) SourceKind {
	studioMatches := signatureMatches(entries, studioSignature)
	if studioMatches >= 4 {
		return SourceKindStudio
	}
	if signatureMatches(entries, worldModelSignature) >= 2 {
		return SourceKindWorldModel
	}
	return SourceKindUnknown
}

func signatureMatches(entries map[int64]LedgerEntry, signature map[int64]string) int {
	matches := 0
	for version, want := range signature {
		if strings.TrimSpace(entries[version].Name) == want {
			matches++
		}
	}
	return matches
}
