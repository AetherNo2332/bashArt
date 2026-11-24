// migrate-studio 是 Studio → world-model 的数据迁移工具入口。
//
// 用法：
//
//	migrate-studio inspect --source-config <path> --report-dir <path>
//	migrate-studio plan    --source-config <path> --target-config <path> --report-dir <path>
//	migrate-studio import  --source-config <path> --target-config <path> --report-dir <path> --import-id <id>
//	migrate-studio verify  --source-config <path> --target-config <path> --report-dir <path>
//
// 配置文件是 JSON：{"driver":"sqlite|postgres","dsn":"...","dataDir":"..."}。
// 连接串与凭据只存在于配置文件，不出现在命令行、日志或报告里。
//
// 四个子命令对源库都只读；只有 import 写目标库。
// 调用方不得把 plan 通过当成迁移完成。
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"yingce/backend/internal/database"
	"yingce/backend/internal/studiomigration"

	"gorm.io/gorm"
)

type connectionConfig struct {
	Driver  string `json:"driver"`
	DSN     string `json:"dsn"`
	DataDir string `json:"dataDir"`
}

func main() {
	if len(os.Args) < 2 {
		fail("用法：migrate-studio inspect|plan --source-config <path> [--target-config <path>] --report-dir <path>")
	}
	phase := strings.ToLower(strings.TrimSpace(os.Args[1]))
	flags := flag.NewFlagSet(phase, flag.ContinueOnError)
	sourceConfig := flags.String("source-config", "", "源库连接配置 JSON 路径")
	targetConfig := flags.String("target-config", "", "目标库连接配置 JSON 路径")
	reportDir := flags.String("report-dir", "", "报告输出目录")
	importID := flags.String("import-id", "", "导入运行标识；同一标识可续跑")
	batchSize := flags.Int("batch-size", 0, "每批行数；0 表示使用默认值")
	expectedSchema := flags.Int64("expected-target-schema", 0, "目标程序支持的结构版本；不匹配则拒绝导入")
	if err := flags.Parse(os.Args[2:]); err != nil {
		fail("参数解析失败")
	}
	if *sourceConfig == "" || *reportDir == "" {
		fail("必须提供 --source-config 与 --report-dir")
	}

	var (
		report studiomigration.Report
		runErr error
	)
	switch phase {
	case string(studiomigration.PhaseInspect):
		report, runErr = runInspect(*sourceConfig)
	case string(studiomigration.PhasePlan):
		if *targetConfig == "" {
			fail("plan 需要 --target-config")
		}
		report, runErr = runPlan(*sourceConfig, *targetConfig)
	case string(studiomigration.PhaseImport):
		if *targetConfig == "" {
			fail("import 需要 --target-config")
		}
		report, runErr = runImport(*sourceConfig, *targetConfig, studiomigration.ImportOptions{
			ImportID:             *importID,
			BatchSize:            *batchSize,
			ExpectedTargetSchema: *expectedSchema,
		})
	case string(studiomigration.PhaseVerify):
		if *targetConfig == "" {
			fail("verify 需要 --target-config")
		}
		report, runErr = runVerify(*sourceConfig, *targetConfig)
	default:
		fail("未知子命令；当前支持 inspect、plan、import、verify")
	}

	// 失败也要落报告，便于排查；报告不含连接串。
	if err := writeReport(*reportDir, phase, report); err != nil {
		fail("写报告失败：" + err.Error())
	}
	if runErr != nil {
		fail(runErr.Error())
	}
	// 阶段结论为 failed 时用退出码表达，让自动化能直接按状态门禁。
	if report.Status != studiomigration.StatusPassed {
		fmt.Printf("%s: %s\n", phase, report.Status)
		fail("阶段结论为 " + string(report.Status) + "，详见报告")
	}
	fmt.Printf("%s: %s\n", phase, report.Status)
}

func runInspect(sourcePath string) (studiomigration.Report, error) {
	report := studiomigration.Report{Phase: studiomigration.PhaseInspect, Status: studiomigration.StatusFailed}
	source, err := open(sourcePath)
	if err != nil {
		return report, err
	}
	inspection, inspectErr := studiomigration.Inspect(source)
	report.SourceKind = inspection.Kind
	report.SourceSchema = inspection.MaxVersion
	report.Issues = inspection.Issues
	report.Counts.SourceTables = inspection.EntryCount
	report.Secrets = &inspection.Secrets
	if inspectErr != nil {
		return report, inspectErr
	}
	if inspection.Secrets.Settings > 0 || inspection.Secrets.Channels > 0 {
		fmt.Printf("WARN 源库有 %d 项配置与 %d 个渠道使用设置密钥加密；迁移不搬运 .settings-key，"+
			"上线前必须手动同步源密钥，否则邮件/渠道/OAuth 等能力在目标端不可用\n",
			inspection.Secrets.Settings, inspection.Secrets.Channels)
	}
	report.Status = studiomigration.StatusPassed
	return report, nil
}

func runPlan(sourcePath, targetPath string) (studiomigration.Report, error) {
	source, err := open(sourcePath)
	if err != nil {
		return studiomigration.Report{Phase: studiomigration.PhasePlan, Status: studiomigration.StatusFailed}, err
	}
	target, err := open(targetPath)
	if err != nil {
		return studiomigration.Report{Phase: studiomigration.PhasePlan, Status: studiomigration.StatusFailed}, err
	}
	return studiomigration.Plan(source, target)
}

func runImport(sourcePath, targetPath string, options studiomigration.ImportOptions) (studiomigration.Report, error) {
	failed := studiomigration.Report{Phase: studiomigration.PhaseImport, Status: studiomigration.StatusFailed}
	source, err := open(sourcePath)
	if err != nil {
		return failed, err
	}
	target, err := open(targetPath)
	if err != nil {
		return failed, err
	}
	return studiomigration.Import(source, target, options)
}

func runVerify(sourcePath, targetPath string) (studiomigration.Report, error) {
	failed := studiomigration.Report{Phase: studiomigration.PhaseVerify, Status: studiomigration.StatusFailed}
	source, err := open(sourcePath)
	if err != nil {
		return failed, err
	}
	target, err := open(targetPath)
	if err != nil {
		return failed, err
	}
	return studiomigration.Verify(source, target)
}

// open 按配置文件打开数据库。错误信息只描述动作，不回显 DSN。
func open(configPath string) (*gorm.DB, error) {
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("读取连接配置失败：%w", err)
	}
	var cfg connectionConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, errors.New("连接配置不是合法 JSON")
	}
	if strings.TrimSpace(cfg.Driver) == "" {
		return nil, errors.New("连接配置缺少 driver")
	}
	db, err := database.Open(database.Config{Driver: cfg.Driver, DSN: cfg.DSN, DataDir: cfg.DataDir})
	if err != nil {
		return nil, fmt.Errorf("连接 %s 失败", cfg.Driver)
	}
	return db, nil
}

func writeReport(dir, phase string, report studiomigration.Report) error {
	if report.GeneratedAt.IsZero() {
		report.GeneratedAt = time.Now().UTC()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	return os.WriteFile(filepath.Join(dir, phase+"-report.json"), encoded, 0o644)
}

// fail 用退出码表达失败，不打印堆栈：调用方靠报告文件获取细节。
func fail(message string) {
	fmt.Fprintln(os.Stderr, "migrate-studio: "+message)
	os.Exit(1)
}
