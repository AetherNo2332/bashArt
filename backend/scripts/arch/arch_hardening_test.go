package main

import (
	"strings"
	"testing"
)

// This file pins the hardening pass: every rule that was widened after the
// independent review has at least one negative case here. A rule without a
// negative case is indistinguishable from a disabled rule.

func TestG1_RejectsExportedFunctionInAPI(t *testing.T) {
	got := runRule(t, "G1", map[string]string{
		"capability/audit/api/contract.go": "package api\n\ntype Recorder interface{ Append() error }\n\nfunc NewRecorder() Recorder { return nil }\n",
	})
	wantFinding(t, got, "may not export function")
}

func TestG1_RejectsExportsOutsideSubpackageFacade(t *testing.T) {
	got := runRule(t, "G1", map[string]string{
		"capability/audit/journal/journal.go":      "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
		"capability/audit/journal/ports.go":        "package journal\n\nimport \"context\"\n\ntype Store interface{ Load(ctx context.Context) error }\n",
	})
	wantFinding(t, got, "outside the \"journal\" facade")
}

func TestG1_SubpackageBudgetCountsEveryFileAsObserve(t *testing.T) {
	consts := "package journal\n\nconst (\n"
	for i := 0; i < 6; i++ {
		consts += "\tConst" + strings.Repeat("A", i+1) + " = " + string(rune('0'+i)) + "\n"
	}
	consts += ")\n"
	files := map[string]string{
		"capability/audit/journal/journal.go": `package journal

type Deps struct{}
type T struct{}
type A struct{}
type B struct{}

func New(deps Deps) (*T, error) { return &T{}, nil }
`,
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
		"capability/audit/journal/table.go":        consts,
	}
	// The observation count spans EVERY non-test file (4 types in the facade +
	// 6 consts in table.go = 10+ symbols). It is still only observe, never a
	// Finding, even for a capability subpackage.
	obs := captureObserve(t, func() { wantClean(t, runRule(t, "G1", files)) })
	if !strings.Contains(obs, "arch: observe:") || !strings.Contains(obs, "subpackage capability/audit/journal") {
		t.Fatalf("expected advisory observe note spanning all files, got %q", obs)
	}
	if !strings.Contains(obs, "symbols=") {
		t.Fatalf("observe note must report the numeric reference line, got %q", obs)
	}
}

func TestG1_RejectsSecondModuleConstructor(t *testing.T) {
	got := runRule(t, "G1", map[string]string{
		"capability/audit/module.go": "package audit\n\ntype Deps struct{}\ntype M struct{}\n\nfunc New(deps Deps) (*M, error) { return &M{}, nil }\n\nfunc NewFromConfig(deps Deps) (*M, error) { return &M{}, nil }\n",
	})
	wantFinding(t, got, "second constructor")
}

func TestG2_RejectsDotImport(t *testing.T) {
	got := runRule(t, "G2", map[string]string{
		"foundation/clock/clock.go": "package clock\n\nimport . \"strings\"\n\nvar _ = TrimSpace\n",
	})
	wantFinding(t, got, "dot-import")
}

func TestG4_RejectsSyncOnceFunc(t *testing.T) {
	got := runRule(t, "G4", map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\nimport \"sync\"\n\nfunc build() func() int { return sync.OnceValue(func() int { return 1 }) }\n",
	})
	wantFinding(t, got, "sync.OnceValue")
}

func TestG4_NamedFuncTypeBagOnlyObserves(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": `package journal

type Hook func() error

type Deps struct {
	A Hook
	B Hook
	C Hook
	D Hook
	E Hook
}
`,
	}
	// Named func types still count toward the numeric approximation, but the
	// whole check is advisory for every domain: observe, zero Findings.
	obs := captureObserve(t, func() { wantClean(t, runRule(t, "G4", files)) })
	if !strings.Contains(obs, "arch: observe:") || !strings.Contains(obs, "function-typed fields") {
		t.Fatalf("expected advisory observe note for named func bag, got %q", obs)
	}
}

func TestG4_NamedFuncTypeBagDoesNotHideHardProperty(t *testing.T) {
	// A func-field bag alongside a banned init() still reports the init() as a
	// hard Finding — the property gate survives the numeric demotion.
	got := runRule(t, "G4", map[string]string{
		"capability/audit/journal/journal.go": `package journal

type Hook func() error

type Deps struct {
	A Hook
	B Hook
	C Hook
	D Hook
	E Hook
}

func init() {}
`,
	})
	wantFinding(t, got, "func init()")
}

func TestG4_RejectsPostConstructionHook(t *testing.T) {
	got := runRule(t, "G4", map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n\nfunc WithClock(now func()) {}\n",
	})
	wantFinding(t, got, "post-construction hook")
}

func TestG4_RejectsRegisterHook(t *testing.T) {
	got := runRule(t, "G4", map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n\nfunc RegisterProvider(name string) {}\n",
	})
	wantFinding(t, got, "post-construction hook")
}

func TestG5_RejectsCompositeSiblingField(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/keys/keys.go":            "package keys\n\ntype Key struct{}\n",
		"capability/audit/keys/keys_test.go":       "package keys\n\nimport \"testing\"\n\nfunc TestKey(t *testing.T) {}\n",
		"capability/audit/journal/journal.go":      "package journal\n\nimport \"example.test/backend/capability/audit/keys\"\n\ntype Deps struct{}\ntype T struct {\n\tlist []keys.Key\n\tnamed map[string]keys.Key\n}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
	})
	wantFinding(t, got, "holds the named sibling type")
}

func TestG5_RejectsEmbeddedSiblingField(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/keys/keys.go":            "package keys\n\ntype Key struct{}\n",
		"capability/audit/keys/keys_test.go":       "package keys\n\nimport \"testing\"\n\nfunc TestKey(t *testing.T) {}\n",
		"capability/audit/journal/journal.go":      "package journal\n\nimport \"example.test/backend/capability/audit/keys\"\n\ntype Deps struct{}\ntype T struct {\n\tkeys.Key\n}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
	})
	wantFinding(t, got, "(embedded)")
}

func TestG5_RejectsSQLInInternal(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/journal/journal.go":        "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go":   "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
		"capability/audit/journal/internal/logic.go": "package internal\n\nimport \"database/sql\"\n\nvar _ *sql.DB\n",
	})
	wantFinding(t, got, "internal/ imports database/sql")
}

func TestG5_RejectsHTTPServerInInternal(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/journal/journal.go":        "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go":   "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
		"capability/audit/journal/internal/logic.go": "package internal\n\nimport \"net/http\"\n\nfunc serve() { _ = http.NewServeMux() }\n",
	})
	wantFinding(t, got, "internal/ may not import net/http")
}

func TestG5_RejectsHTTPImportInInternal(t *testing.T) {
	// identity used to need *http.Request in this layer; after the neutral
	// OutboundRequest refactor no internal package may import net/http at all.
	got := runRule(t, "G5", map[string]string{
		"capability/audit/journal/journal.go":        "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go":   "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
		"capability/audit/journal/internal/logic.go": "package internal\n\nimport \"net/http\"\n\nfunc build() *http.Request { req, _ := http.NewRequest(http.MethodGet, \"https://example.com\", nil); return req }\n",
	})
	wantFinding(t, got, "internal/ may not import net/http")
}

func TestG5_RejectsSubpackageWithoutTest(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
	})
	wantFinding(t, got, "has no \"journal_test.go\"")
}

func TestG5_RejectsNetAndSkipInSubpackageTests(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go": `package journal

import (
	"net/http"
	"testing"
)

func TestNew(t *testing.T) {
	t.Skipf("needs %s", http.MethodGet)
	t.SkipNow()
}
`,
	})
	wantFinding(t, got, "net/http")
	wantFinding(t, got, "t.Skip")
}

func TestG5_CatchesChainedTransactionCall(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/journal/journal.go": `package journal

type Txer interface{ Begin() }
type DB struct{ Tx Txer }

type Deps struct{ DB DB }

type T struct{ deps Deps }

func New(deps Deps) (*T, error) { return &T{deps: deps}, nil }

func (t *T) Run() { t.deps.DB.Tx.Begin() }
`,
	})
	wantFinding(t, got, "transaction token")
}

func TestG6_CatchesReferencesOnTheNextLine(t *testing.T) {
	files := cleanModule()
	files["migrations/00001_audit.sql"] = `CREATE TABLE IF NOT EXISTS admin_audit_events (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL
  REFERENCES users(id)
);
`
	wantFinding(t, runRule(t, "G6", files), "cross-domain foreign keys")
}

func TestG6_AcceptsAModulesOwnedMigration(t *testing.T) {
	files := map[string]string{
		"modules/project/api/contract.go": "package api\n\ntype Project struct{}\n",
		"modules/project/module.go":       "package project\n\ntype M struct{}\n",
		"migrations/00006_project.sql":    "CREATE TABLE IF NOT EXISTS project_items (id TEXT PRIMARY KEY);\n",
		"migrations/ownership.txt":        "project_items project\n",
	}
	wantClean(t, runRule(t, "G6", files))
}
