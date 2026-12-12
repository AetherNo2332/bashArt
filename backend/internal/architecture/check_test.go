package architecture

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testBackend(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files["go.mod"] = "module yingce/backend\n\ngo 1.25.0\n"
	for name, body := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func hasRule(findings []Finding, rule string) bool {
	for _, finding := range findings {
		if finding.Rule == rule {
			return true
		}
	}
	return false
}

func TestAgentScopeMatchesForkLayout(t *testing.T) {
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"internal/app/cloud_agent.go", true},
		{"internal/app/cloud_agent_runtime.go", true},
		{"internal/app/agent_subagent_runtime.go", true},
		{"internal/app/cloud_agent_runtime_test.go", true},
		{"cmd/server/bootstrap/cloud_agent_runtime.go", true},
		{"cmd/server/bootstrap/agent_protocol.go", true},
		{"cmd/server/bootstrap/host.go", true},
		{"internal/app/provider_text.go", false},
		{"internal/app/canvas_storyboard_split.go", false},
		{"internal/handler/agent.go", true},
		{"internal/handler/internal_agent.go", true},
		{"internal/handler/user_data.go", false},
		{"internal/agentcontext/checkpoint.go", true},
		{"internal/agentcontext/durable_checkpoint.go", true},
		{"internal/agentmemory/document.go", true},
		{"internal/agentmemory/document/snapshot.go", true},
		{"internal/agentmemoryx/x.go", false},
		{"internal/canvas/connection/manual.go", true},
		{"internal/canvas/connection/policy.go", false},
		{"internal/canvas/layout/document.go", true},
		{"internal/canvas/layout/layout.go", false},
		{"internal/canvas/commands/service.go", false},
		{"internal/protocol/text_agent_stream_parser.go", true},
		{"internal/protocol/request_body.go", false},
	} {
		if got := InAgentScope(tc.path); got != tc.want {
			t.Errorf("InAgentScope(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestRejectsAgentDomainImportsOfAppAndService(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/agentcontext/bad.go": `package agentcontext
import (
 _ "yingce/backend/internal/app"
 _ "yingce/backend/internal/service/nested"
 _ "yingce/backend/internal/apps"
)
`})
	findings, err := Check(root, Baseline{Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 || !hasRule(findings, "dependency") {
		t.Fatalf("dependency imports not caught exactly: %+v", findings)
	}
}

// agentmemory 根包保持纯规则：repository/database 由 document 或服务层使用，
// document 的实现细节也不回流根包，避免纯规则包长出持久化依赖。
func TestRejectsAgentMemoryRootImportsOfRepositoryAndDocument(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/agentmemory/bad.go": `package agentmemory
import (
 _ "yingce/backend/internal/repository"
 _ "yingce/backend/internal/database"
 _ "yingce/backend/internal/agentmemory/document"
)
`,
		"internal/agentmemory/document/ok.go": "package document\nimport _ \"yingce/backend/internal/repository\"\n",
	})
	findings, err := Check(root, Baseline{Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 3 || !hasRule(findings, "dependency") {
		t.Fatalf("agentmemory root imports not caught exactly: %+v", findings)
	}
}

func TestHandlerAndAppMayImportServiceAndApp(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/handler/agent.go":     "package handler\nimport _ \"yingce/backend/internal/service\"\n",
		"internal/app/cloud_agent_x.go": "package app\nimport _ \"yingce/backend/internal/app/sub\"\n",
	})
	findings, err := Check(root, Baseline{Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if hasRule(findings, "dependency") {
		t.Fatalf("handler/app imports are allowed by the layering: %+v", findings)
	}
}

func TestRejectsAliasedProtocolMapsAndAllowsRawMessage(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/agentcontext/dto.go": `package agentcontext
import "encoding/json"
type hidden = map[string]interface{}
type Response struct { Payload hidden }
func Send(value hidden) {}
type Request struct { Raw json.RawMessage; Fields map[string]json.RawMessage }
func Accept(value Request) json.RawMessage { return value.Raw }
`})
	findings, err := Check(root, Baseline{Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 || !hasRule(findings, "untyped_protocol_map") {
		t.Fatalf("want only Response.Payload and Send to fail: %+v", findings)
	}
}

func TestFunctionSizeAndComplexityGuardCatchesNewDebt(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/app/cloud_agent_bad.go": "package app\nfunc long(x bool) {\n" + strings.Repeat("if x {}\n", 125) + "}\n"})
	findings, err := Check(root, Baseline{Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{"function_lines", "complexity"} {
		if !hasRule(findings, rule) {
			t.Errorf("missed %s: %+v", rule, findings)
		}
	}
}

func TestLargeFileWithSmallFunctionsHasNoFileLineLimit(t *testing.T) {
	var body strings.Builder
	body.WriteString("package canvas\n")
	for i := 0; i < 250; i++ {
		fmt.Fprintf(&body, "func value%d() int {\nreturn %d\n}\n", i, i)
	}
	root := testBackend(t, map[string]string{"internal/canvas/large.go": body.String()})
	findings, err := Check(root, Baseline{Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("file length alone must not create architecture debt: %+v", findings)
	}
}

// 把逻辑塞进闭包不能绕过上限：闭包单独度量，ID 按外层函数名和闭包序号稳定生成。
func TestClosuresAreMeasuredSeparately(t *testing.T) {
	body := "package app\nfunc outer(x bool) {\n\tf := func() {\n" + strings.Repeat("\t\tif x {}\n", 25) + "\t}\n\tf()\n}\n"
	root := testBackend(t, map[string]string{"internal/app/cloud_agent_closure.go": body})
	findings, err := Check(root, Baseline{Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].ID != "internal/app/cloud_agent_closure.go:func:outer.func1:complexity" {
		t.Fatalf("closure complexity must be reported on its own ID: %+v", findings)
	}
}

func TestPackageLevelFunctionLiteralsAreMeasured(t *testing.T) {
	body := "package app\nvar handler = func(x bool) {\n" + strings.Repeat("\tif x {}\n", 125) + "}\n"
	root := testBackend(t, map[string]string{"internal/app/cloud_agent_var.go": body})
	findings, err := Check(root, Baseline{Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"internal/app/cloud_agent_var.go:func:handler.func1:lines":      true,
		"internal/app/cloud_agent_var.go:func:handler.func1:complexity": true,
	}
	if len(findings) != len(want) || !want[findings[0].ID] || !want[findings[1].ID] {
		t.Fatalf("package-level function literal must be measured: %+v", findings)
	}
}

func TestBaselineCannotHideGrowthAndMustRatchetDown(t *testing.T) {
	root := testBackend(t, map[string]string{"internal/app/cloud_agent_big.go": "package app\nfunc long() {\n" + strings.Repeat("// filler\n", 125) + "}\n"})
	metrics, err := Scan(root)
	if err != nil || len(metrics) != 1 {
		t.Fatalf("metrics=%+v err=%v", metrics, err)
	}
	baseline := Baseline{Version: 1, Allowances: []Allowance{{ID: metrics[0].ID, Max: metrics[0].Value, Reason: "existing file, reviewed"}}}
	if findings, err := Check(root, baseline); err != nil || len(findings) != 0 {
		t.Fatalf("reviewed unchanged baseline should pass: %+v (%v)", findings, err)
	}
	baseline.Allowances[0].Max--
	if findings, _ := Check(root, baseline); len(findings) == 0 {
		t.Fatal("growth passed ratchet")
	}
	baseline.Allowances[0].Max += 2
	if findings, _ := Check(root, baseline); !hasRule(findings, "stale_baseline") {
		t.Fatalf("reduction must lower baseline: %+v", findings)
	}
}

func TestBaselineRejectsBlanketOrDuplicateExceptions(t *testing.T) {
	for _, body := range []string{
		`{"version":0}`,
		`{"version":1,"allowances":[{"id":"*","max":1,"reason":"r"}]}`,
		`{"version":1,"allowances":[{"id":"internal/app/x.go:file_lines","max":0,"reason":"r"}]}`,
		`{"version":1,"allowances":[{"id":"internal/app/x.go:file_lines","max":1,"reason":" "}]}`,
		`{"version":1,"allowances":[{"id":"same","max":1,"reason":"r"},{"id":"same","max":1,"reason":"r"}]}`,
	} {
		if _, err := DecodeBaseline([]byte(body)); err == nil {
			t.Errorf("invalid baseline accepted: %s", body)
		}
	}
	if _, err := json.Marshal(Baseline{Version: 1}); err != nil {
		t.Fatal(err)
	}
}

// capability 不得回流 business_domain / agent / repository；agent 不得回流
// business_domain。capability 之间、agent -> capability 仍然允许。
func TestCapabilityDependencyRules(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/task/bad.go": `package task
import (
	_ "yingce/backend/internal/canvas"
	_ "yingce/backend/internal/repository"
	_ "yingce/backend/internal/agentcontext"
	_ "yingce/backend/internal/generation"
)
`,
		"internal/agentcontext/bad.go": "package agentcontext\nimport _ \"yingce/backend/internal/platform\"\n",
		"internal/agentcontext/ok.go":  "package agentcontext\nimport _ \"yingce/backend/internal/task\"\n",
		"internal/canvas/ok.go":        "package canvas\nimport _ \"yingce/backend/internal/repository\"\n",
	})
	findings, err := ScanCapabilityDependencies(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"internal/task/bad.go->yingce/backend/internal/canvas":           "capability_dependency",
		"internal/task/bad.go->yingce/backend/internal/repository":       "capability_dependency",
		"internal/task/bad.go->yingce/backend/internal/agentcontext":     "capability_dependency",
		"internal/agentcontext/bad.go->yingce/backend/internal/platform": "agent_domain_dependency",
	}
	if len(findings) != len(want) {
		t.Fatalf("want %d O3 findings, got %+v", len(want), findings)
	}
	for _, finding := range findings {
		if want[finding.ID] != finding.Rule {
			t.Errorf("unexpected finding %+v", finding)
		}
	}
}

func TestCapabilityDependencyBaselineValidation(t *testing.T) {
	valid := `{"version":1,"allowances":[{"id":"internal/task/x.go->yingce/backend/internal/repository","reason":"existing"}]}`
	if _, err := DecodeCapabilityDependencyBaseline([]byte(valid)); err != nil {
		t.Fatalf("valid baseline rejected: %v", err)
	}
	for _, body := range []string{
		`{"version":0}`,
		`{"version":1,"allowances":[{"id":"","reason":"r"}]}`,
		`{"version":1,"allowances":[{"id":"internal/task/*.go->yingce/backend/internal/repository","reason":"r"}]}`,
		`{"version":1,"allowances":[{"id":"internal/task/x.go->yingce/backend/internal/repository","reason":" "}]}`,
		`{"version":1,"allowances":[{"id":"internal/task/x.go->yingce/backend/internal/repository","reason":"r"},{"id":"internal/task/x.go->yingce/backend/internal/repository","reason":"r"}]}`,
		`{"version":1,"allowances":[{"id":"internal/task/x.go","reason":"r"}]}`,
	} {
		if _, err := DecodeCapabilityDependencyBaseline([]byte(body)); err == nil {
			t.Errorf("invalid capability baseline accepted: %s", body)
		}
	}
}

// internal/agent 与 internal/drama 是新拆包，必须从零负债开始：基线里出现任一侧
// 都直接拒绝，而不是留待后续清理。
func TestCapabilityDependencyBaselineRejectsAgentAndDramaDebt(t *testing.T) {
	for _, body := range []string{
		`{"version":1,"allowances":[{"id":"internal/agent/runtime/x.go->yingce/backend/internal/repository","reason":"r"}]}`,
		`{"version":1,"allowances":[{"id":"internal/drama/rules/x.go->yingce/backend/internal/repository","reason":"r"}]}`,
		`{"version":1,"allowances":[{"id":"internal/task/x.go->yingce/backend/internal/agent/runtime","reason":"r"}]}`,
		`{"version":1,"allowances":[{"id":"internal/task/x.go->yingce/backend/internal/drama/rules","reason":"r"}]}`,
	} {
		_, err := DecodeCapabilityDependencyBaseline([]byte(body))
		if err == nil || !strings.Contains(err.Error(), "agent/drama must start with zero O3 debt") {
			t.Errorf("agent/drama debt accepted: %s (%v)", body, err)
		}
	}
}

func TestCapabilityDependencyBaselineRatchet(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/task/legacy.go": "package task\nimport _ \"yingce/backend/internal/repository\"\n",
	})
	findings, err := ScanCapabilityDependencies(root)
	if err != nil || len(findings) != 1 {
		t.Fatalf("scan = %+v, %v", findings, err)
	}
	baseline := CapabilityDependencyBaseline{Version: 1, Allowances: []CapabilityDependencyAllowance{{ID: findings[0].ID, Reason: "existing"}}}
	if checked, err := CheckCapabilityDependencies(root, baseline); err != nil || len(checked) != 0 {
		t.Fatalf("baselined debt must pass: %+v, %v", checked, err)
	}
	if checked, _ := CheckCapabilityDependencies(root, CapabilityDependencyBaseline{Version: 1}); len(checked) != 1 || checked[0].Rule != "capability_dependency" {
		t.Fatalf("new debt must fail: %+v", checked)
	}
	baseline.Allowances = append(baseline.Allowances, CapabilityDependencyAllowance{ID: "internal/ark/gone.go->yingce/backend/internal/platform", Reason: "resolved"})
	if checked, _ := CheckCapabilityDependencies(root, baseline); len(checked) != 1 || checked[0].Rule != "capability_dependency_stale" {
		t.Fatalf("resolved entry must be stale: %+v", checked)
	}
}

// 工作区检查：新增或增长的超标、已改善却没下调的基线都会失败。没有重新生成基线的开关：
// 存量只能下调或删除，新代码必须满足上限。
func TestWorkspaceArchitecture(t *testing.T) {
	body, err := os.ReadFile("baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := DecodeBaseline(body)
	if err != nil {
		t.Fatal(err)
	}
	findings, err := Check(filepath.Join("..", ".."), baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) > 0 {
		t.Fatal("backend architecture check failed:\n" + FormatFindings(findings))
	}
}

// O3 工作区检查：capability/agent 的跨角色违例只能通过独立基线登记，且基线
// 必须逐条对应现存 import；新增或 stale 都会失败。
func TestCapabilityDependencyArchitecture(t *testing.T) {
	body, err := os.ReadFile("capability_dependency_baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := DecodeCapabilityDependencyBaseline(body)
	if err != nil {
		t.Fatal(err)
	}
	if baseline.Target == nil {
		t.Fatal("committed O3 baseline must carry a decreasing target sentinel")
	}
	findings, err := CheckCapabilityDependencies(filepath.Join("..", ".."), baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) > 0 {
		t.Fatal("capability dependency check failed:\n" + FormatFindings(findings))
	}
}

func TestCapabilityDependencyTargetRules(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/task/legacy.go": "package task\nimport _ \"yingce/backend/internal/repository\"\n",
	})
	findings, err := ScanCapabilityDependencies(root)
	if err != nil || len(findings) != 1 {
		t.Fatalf("scan = %+v, %v", findings, err)
	}
	allowance := CapabilityDependencyAllowance{ID: findings[0].ID, Reason: "existing"}
	one := 1
	baseline := CapabilityDependencyBaseline{Version: 1, Target: &one, Allowances: []CapabilityDependencyAllowance{allowance}}
	report, err := CheckCapabilityDependenciesReport(root, baseline)
	if err != nil || len(report.Findings) != 0 || len(report.Warnings) != 0 {
		t.Fatalf("count at target must pass: %+v, %v", report, err)
	}
	zero := 0
	baseline.Target = &zero
	report, err = CheckCapabilityDependenciesReport(root, baseline)
	if err != nil || len(report.Findings) != 1 || report.Findings[0].Rule != capabilityDependencyTargetRule ||
		report.Findings[0].Value != 1 || report.Findings[0].Limit != 0 {
		t.Fatalf("count above target must fail with actual/limit: %+v, %v", report, err)
	}
	// Below target with a stale entry: stale stays hard, loose target is advisory.
	baseline.Target = &one
	if err := os.Remove(filepath.Join(root, "internal/task/legacy.go")); err != nil {
		t.Fatal(err)
	}
	report, err = CheckCapabilityDependenciesReport(root, baseline)
	if err != nil || len(report.Findings) != 1 || !hasRule(report.Findings, "capability_dependency_stale") {
		t.Fatalf("stale entry must remain a hard finding: %+v, %v", report, err)
	}
	if len(report.Warnings) != 1 || report.Warnings[0].Rule != capabilityDependencyTargetLooseRule {
		t.Fatalf("loose target must be advisory: %+v", report.Warnings)
	}
}

func TestCompareCapabilityDependencyBaselinesTargetOnlyDecreases(t *testing.T) {
	two, one, three := 2, 1, 3
	allowances := []CapabilityDependencyAllowance{{ID: "internal/task/x.go->yingce/backend/internal/repository", Reason: "r"}}
	previous := CapabilityDependencyBaseline{Version: 1, Target: &two, Allowances: allowances}
	for _, tc := range []struct {
		name     string
		previous CapabilityDependencyBaseline
		current  CapabilityDependencyBaseline
		fail     bool
	}{
		{"lower", previous, CapabilityDependencyBaseline{Version: 1, Target: &one, Allowances: allowances}, false},
		{"same", previous, CapabilityDependencyBaseline{Version: 1, Target: &two, Allowances: allowances}, false},
		{"raise", previous, CapabilityDependencyBaseline{Version: 1, Target: &three, Allowances: allowances}, true},
		{"removed", previous, CapabilityDependencyBaseline{Version: 1, Allowances: allowances}, true},
		{"first introduction", CapabilityDependencyBaseline{Version: 1, Allowances: allowances}, CapabilityDependencyBaseline{Version: 1, Target: &one, Allowances: allowances}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CompareCapabilityDependencyBaselines(tc.previous, tc.current)
			if (len(got) > 0) != tc.fail {
				t.Fatalf("findings: %+v", got)
			}
			if tc.fail && got[0].Rule != capabilityDependencyTargetLoosenedRule {
				t.Fatalf("wrong rule: %+v", got)
			}
		})
	}
}

func TestCapabilityDependencyBaselineTargetEncodeDecode(t *testing.T) {
	one := 1
	baseline := CapabilityDependencyBaseline{
		Version: 1, Target: &one,
		Allowances: []CapabilityDependencyAllowance{{ID: "internal/task/x.go->yingce/backend/internal/repository", Reason: "r"}},
	}
	body, err := EncodeCapabilityDependencyBaseline(baseline)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeCapabilityDependencyBaseline(body)
	if err != nil || decoded.Version != 1 || decoded.Target == nil || *decoded.Target != 1 {
		t.Fatalf("target must survive encode/decode without a version bump: %+v, %v", decoded, err)
	}
	legacy, err := DecodeCapabilityDependencyBaseline([]byte(`{"version":1,"allowances":[]}`))
	if err != nil || legacy.Target != nil {
		t.Fatalf("missing target must stay backward compatible: %+v, %v", legacy, err)
	}
	for _, invalid := range []string{
		`{"version":1,"target":-1,"allowances":[]}`,
		`{"version":1,"target":1,"allowances":[]}`,
	} {
		if _, err := DecodeCapabilityDependencyBaseline([]byte(invalid)); err == nil {
			t.Errorf("invalid O3 target accepted: %s", invalid)
		}
	}
}
