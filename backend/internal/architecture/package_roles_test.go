package architecture

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnknownInternalPackageRequiresClassification(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/newdomain/rules.go": "package newdomain\n",
	})
	findings, err := Check(root, Baseline{Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Rule != "package_classification" {
		t.Fatalf("unknown package must be reported before assigning a role: %+v", findings)
	}
	findings, err = Check(root, Baseline{Version: 1, Allowances: []Allowance{{
		ID: findings[0].ID, Max: 1, Reason: "attempted classification bypass",
	}}})
	if err != nil || !hasRule(findings, "package_classification") {
		t.Fatalf("classification cannot be baselined: %+v, %v", findings, err)
	}
}

func TestClassifiedDomainsCanStillImportEachOther(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/canvas/rules.go": "package canvas\nimport _ \"yingce/backend/internal/assets\"\n",
	})
	findings, err := Check(root, Baseline{Version: 1})
	if err != nil || len(findings) != 0 {
		t.Fatalf("classification must not forbid every cross-domain import: %+v, %v", findings, err)
	}
}

// 四类语义角色必须覆盖 internal/ 下每一个一级包；新包在登记前仍由
// packageClassificationFindings 拦截。
func TestPackageRoleCoversEveryInternalTopLevel(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join("..", "..", "internal"))
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{
		roleHandler: true, roleService: true, roleApp: true, roleRepository: true,
		roleModel: true, roleDatabase: true, roleCapability: true,
		roleBusinessDomain: true, roleAgent: true, roleFoundation: true,
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		role := packageRoleOf(entry.Name())
		if role == "" {
			t.Errorf("internal/%s has no explicit role", entry.Name())
			continue
		}
		if !known[role] {
			t.Errorf("internal/%s has unknown role %q", entry.Name(), role)
		}
		seen[role] = true
	}
	for _, role := range []string{roleCapability, roleBusinessDomain, roleAgent, roleFoundation} {
		if !seen[role] {
			t.Errorf("role %q covers no internal top-level package", role)
		}
	}
}

func TestSemanticRoleQueries(t *testing.T) {
	for _, top := range []string{
		"apierr", "architecture", "buildinfo", "config", "correlation", "kernel",
		"logging", "observability", "outbound", "protocol", "redact", "retrypolicy", "storage",
	} {
		if got := packageRoleOf(top); got != roleFoundation {
			t.Errorf("packageRoleOf(%q) = %q, want %q", top, got, roleFoundation)
		}
	}
	for _, top := range []string{
		"access", "analytics", "appearance", "ark", "assets", "audit", "auth", "authz",
		"billing", "channeladmin", "durablejob", "emailidentity", "emailtpl", "generation",
		"hostupdate", "identity", "inspirations", "jianying", "logicalmodel", "payment",
		"policysettings", "poselibrary", "production", "prompts", "provider", "providercatalog",
		"skills", "sms", "systeminfo", "task", "taskadapters", "taskcenter", "timeline",
		"tools", "transcode", "updaterclient", "workbench",
	} {
		if !isCapabilityRole(top) {
			t.Errorf("isCapabilityRole(%q) = false, want true", top)
		}
	}
	for _, top := range []string{
		"canvas", "canvascommand", "creationplatform", "ecommerceagent", "ecommercecatalog",
		"ecommerceknowledge", "ecommerceskills", "platform", "shortplay",
	} {
		if got := packageRoleOf(top); got != roleBusinessDomain {
			t.Errorf("packageRoleOf(%q) = %q, want %q", top, got, roleBusinessDomain)
		}
	}
	for _, top := range []string{"agentcontext", "agentmemory", "agentprofiles", "agentreceipt"} {
		if got := packageRoleOf(top); got != roleAgent {
			t.Errorf("packageRoleOf(%q) = %q, want %q", top, got, roleAgent)
		}
	}
	if isCapabilityRole("canvas") || isCapabilityRole("protocol") || isCapabilityRole("newdomain") {
		t.Fatal("capability role leaked to a non-capability package")
	}
}

// 细分角色在旧 layerViolation 中沿用原 domain 待遇，O3 规则另行收紧。
func TestSemanticRolesKeepLegacyLayerRules(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		want     bool
	}{
		{"task", "app", true},
		{"task", "service", true},
		{"task", "repository", false},
		{"canvas", "handler", true},
		{"agentcontext", "service", true},
		{"protocol", "app", true},
		{"model", "repository", true},
		{"model", "kernel", false},
	} {
		if got := layerViolation(tc.from, tc.to); got != tc.want {
			t.Errorf("layerViolation(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}
