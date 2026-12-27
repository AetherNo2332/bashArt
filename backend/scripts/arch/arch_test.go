package main

import (
	"io"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// fixture loads a synthetic module from MapFS. Every negative test below feeds
// one deliberate violation and asserts the guard reports it: a guard that never
// fails is indistinguishable from a disabled guard.
func fixture(t *testing.T, files map[string]string) *Project {
	t.Helper()
	m := fstest.MapFS{}
	if _, ok := files["go.mod"]; !ok {
		m["go.mod"] = &fstest.MapFile{Data: []byte("module example.test/backend\n\ngo 1.24.0\n")}
	}
	for name, body := range files {
		m[name] = &fstest.MapFile{Data: []byte(body)}
	}
	p, err := Load(m, "")
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}
	return p
}

func runRule(t *testing.T, id string, files map[string]string) []Finding {
	t.Helper()
	p := fixture(t, files)
	for _, r := range rules() {
		if r.ID == id {
			return r.Run(p)
		}
	}
	t.Fatalf("unknown rule %q", id)
	return nil
}

func wantFinding(t *testing.T, got []Finding, contains string) {
	t.Helper()
	if len(got) == 0 {
		t.Fatalf("expected a finding containing %q, guard reported none", contains)
	}
	for _, f := range got {
		if strings.Contains(f.Detail, contains) {
			return
		}
	}
	t.Fatalf("no finding contains %q; got %v", contains, got)
}

func wantClean(t *testing.T, got []Finding) {
	t.Helper()
	if len(got) != 0 {
		t.Fatalf("expected no findings, got %d: %v", len(got), got)
	}
}

// captureObserve runs fn with os.Stdout redirected to a pipe and returns what
// `arch: observe` wrote. It is how the advisory (non-failing) path is tested:
// a demoted budget check must emit observe text AND produce zero Findings.
func captureObserve(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	fn()
	w.Close()
	os.Stdout = old
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read observe pipe: %v", err)
	}
	r.Close()
	return string(out)
}

// cleanModule is the intended shape: one capability with api, facade, module,
// one invariant subpackage, store, surface, migration and manifest.
func cleanModule() map[string]string {
	return map[string]string{
		"capability/audit/api/contract.go": `package api

type Recorder interface {
	Append(entry Entry) error
}

type Entry struct {
	ActorUserID string
	Action      string
}
`,
		"capability/audit/api/deps.go": `package api

type Journal interface {
	Insert(entry Entry) error
}

type Deps struct {
	Journal Journal
}
`,
		"capability/audit/api/errors.go": `package api

import "errors"

var ErrInvalidEntry = errors.New("audit: invalid entry")
`,
		"capability/audit/api/contracttest/contracttest.go": `package contracttest

import (
	"testing"

	"example.test/backend/capability/audit/api"
)

func Run(t *testing.T, newRecorder func(api.Deps) (api.Recorder, error)) {}
`,
		"capability/audit/facade.go": `package audit

import "example.test/backend/capability/audit/api"

type Recorder = api.Recorder
type Entry = api.Entry
`,
		"capability/audit/module.go": `package audit

import (
	"example.test/backend/capability/audit/api"
	"example.test/backend/capability/audit/journal"
)

type Module struct {
	journal *journal.T
}

func New(deps api.Deps) (*Module, error) {
	inner, err := journal.New(journal.Deps{Insert: deps.Journal.Insert})
	if err != nil {
		return nil, err
	}
	return &Module{journal: inner}, nil
}

func (m *Module) Append(entry api.Entry) error { return m.journal.Append(entry) }
`,
		"capability/audit/journal/journal.go": `package journal

type Deps struct {
	Insert func(entry Entry) error
}

type Entry struct {
	ActorUserID string
}

type T struct {
	deps Deps
}

func New(deps Deps) (*T, error) {
	return &T{deps: deps}, nil
}

func (t *T) Append(entry Entry) error { return t.deps.Insert(entry) }

func (t *T) Validate(entry Entry) bool { return entry.ActorUserID != "" }
`,
		"capability/audit/journal/internal/logic.go": `package internal

func Check(actor string) bool { return actor != "" }
`,
		"capability/audit/journal/journal_test.go": `package journal

import "testing"

func TestAppend_RejectsMissingActor(t *testing.T) {
	calls := 0
	inner, err := New(Deps{Insert: func(entry Entry) error {
		calls++
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := inner.Append(Entry{ActorUserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
}
`,
		"capability/audit/store/store.go": `package store

import (
	"example.test/backend/capability/audit/api"
	"example.test/backend/foundation/tx"
)

type Deps struct {
	DB tx.DB
}

type S struct {
	deps Deps
}

func New(deps Deps) (*S, error) { return &S{deps: deps}, nil }

func (s *S) Insert(entry api.Entry) error { return nil }
`,
		"capability/audit/surface/http/handler.go": `package http

import (
	"log"

	"example.test/backend/capability/audit"
)

func Register(module *audit.Module) {
	log.Printf("audit http registered")
}
`,
		"foundation/clock/clock.go": `package clock

import "time"

type NowFunc func() time.Time

type Deps struct {
	Now NowFunc
}

type Clock struct {
	now NowFunc
}

func New(deps Deps) (Clock, error) { return Clock{now: deps.Now}, nil }

func (c Clock) Now() time.Time { return c.now() }
`,
		"migrations/00001_audit.sql": `CREATE TABLE IF NOT EXISTS admin_audit_events (
  id TEXT PRIMARY KEY,
  actor_user_id TEXT NOT NULL,
  action TEXT NOT NULL
);
`,
		"migrations/ownership.txt": "admin_audit_events audit\n",
	}
}

func TestGuardSuite_CleanModuleHasZeroFindings(t *testing.T) {
	p := fixture(t, cleanModule())
	for _, r := range rules() {
		if got := r.Run(p); len(got) != 0 {
			t.Errorf("%s flagged the intended shape: %v", r.ID, got)
		}
	}
}

func TestG1_APIBudgetOverflowOnlyObserves(t *testing.T) {
	var b strings.Builder
	b.WriteString("package api\n\nconst (\n")
	for i := 0; i < maxAPISymbols+1; i++ {
		b.WriteString("\tSymbol" + string(rune('A'+i%26)) + string(rune('a'+i/26)) + " = \"x\"\n")
	}
	b.WriteString(")\n")
	files := map[string]string{"capability/audit/api/types.go": b.String()}
	// A capability API over the numeric reference line must NOT fail: it emits
	// `arch: observe` for every domain and produces zero Findings.
	obs := captureObserve(t, func() { wantClean(t, runRule(t, "G1", files)) })
	if !strings.Contains(obs, "arch: observe:") || !strings.Contains(obs, "not an admission gate") {
		t.Fatalf("expected advisory observe note, got %q", obs)
	}
	// Same overflow in a business module follows the identical observe path.
	modFiles := map[string]string{"modules/canvas/api/types.go": b.String()}
	obsMod := captureObserve(t, func() { wantClean(t, runRule(t, "G1", modFiles)) })
	if !strings.Contains(obsMod, "arch: observe:") || !strings.Contains(obsMod, "modules/canvas/api") {
		t.Fatalf("expected module api observe note, got %q", obsMod)
	}
}

func TestG1_APIBudgetHardPropertyStillFails(t *testing.T) {
	// Raising the numeric ceiling must not relax the kind whitelist: an exported
	// function in a capability api/ stays a hard Finding.
	got := runRule(t, "G1", map[string]string{
		"capability/audit/api/contract.go": "package api\n\nfunc Helper() {}\n",
	})
	wantFinding(t, got, "may not export function")
}

func TestG1_RejectsORMInAPI(t *testing.T) {
	got := runRule(t, "G1", map[string]string{
		"capability/audit/api/dto.go": `package api

type Entry struct {
	ID string ` + "`gorm:\"primaryKey\"`" + `
}
`,
	})
	wantFinding(t, got, "gorm struct tag")
}

func TestG1_SubpackageMethodOverflowOnlyObserves(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": `package journal

type Deps struct{}

type T struct{}

func New(deps Deps) (*T, error) { return &T{}, nil }

func (t *T) A() {}
func (t *T) B() {}
func (t *T) C() {}
func (t *T) D() {}
`,
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
	}
	// Over the exported-method reference line: observe only, zero Findings.
	obs := captureObserve(t, func() { wantClean(t, runRule(t, "G1", files)) })
	if !strings.Contains(obs, "arch: observe:") || !strings.Contains(obs, "methods=4") {
		t.Fatalf("expected advisory observe note for method overflow, got %q", obs)
	}
}

func TestG1_SubpackageHardPropertyStillFails(t *testing.T) {
	// Even with one constructor and a normal export count, exporting from a
	// non-facade file stays a hard Finding — the property gate was not relaxed.
	got := runRule(t, "G1", map[string]string{
		"capability/audit/journal/journal.go":      "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
		"capability/audit/journal/ports.go":        "package journal\n\ntype Leaked interface{ Do() }\n",
	})
	wantFinding(t, got, "outside the \"journal\" facade")
}

func TestG1_RejectsMissingFacade(t *testing.T) {
	got := runRule(t, "G1", map[string]string{
		"capability/audit/journal/helper.go": "package journal\n\nfunc Helper() {}\n",
	})
	wantFinding(t, got, "has no")
}

func TestG1_RejectsSecondConstructor(t *testing.T) {
	got := runRule(t, "G1", map[string]string{
		"capability/audit/journal/journal.go": `package journal

type Deps struct{}
type T struct{}
type U struct{}

func New(deps Deps) (*T, error) { return &T{}, nil }
func NewWithClock(deps Deps) (*U, error) { return &U{}, nil }
`,
	})
	wantFinding(t, got, "NewWithClock")
}

func TestG2_FoundationCannotImportBusiness(t *testing.T) {
	got := runRule(t, "G2", map[string]string{
		"foundation/clock/clock.go": `package clock

import "example.test/backend/capability/audit/api"

var _ api.Entry
`,
	})
	wantFinding(t, got, "foundation/ is pure")
}

func TestG2_FoundationCannotImportDB(t *testing.T) {
	got := runRule(t, "G2", map[string]string{
		"foundation/clock/clock.go": "package clock\n\nimport \"gorm.io/gorm\"\n\nvar _ gorm.DB\n",
	})
	wantFinding(t, got, "foundation/ is pure")
}

func TestG2_FoundationSQLOnlyAllowedInSQLDB(t *testing.T) {
	// foundation/sqldb is the whitelisted standard-library execution face:
	// importing database/sql there must not be flagged.
	clean := runRule(t, "G2", map[string]string{
		"foundation/sqldb/sqldb.go": `package sqldb

import "database/sql"

type DB struct{ conn *sql.DB }
`,
	})
	wantClean(t, clean)

	// Every other foundation package stays driver-free.
	got := runRule(t, "G2", map[string]string{
		"foundation/clock/clock.go": "package clock\n\nimport \"database/sql\"\n\nvar _ *sql.DB\n",
	})
	wantFinding(t, got, "foundation/ is pure")
}

func TestG2_CapabilityCannotImportModules(t *testing.T) {
	got := runRule(t, "G2", map[string]string{
		"capability/audit/api/contract.go": "package api\n\ntype Recorder interface{ Append() error }\n",
		"capability/audit/journal/journal.go": `package journal

import "example.test/backend/modules/project/api"

var _ project.Project
`,
	})
	wantFinding(t, got, "capability/ may not import")
}

func TestG2_CrossDomainMustTargetAPI(t *testing.T) {
	files := map[string]string{
		"capability/audit/api/contract.go":   "package api\n\ntype Recorder interface{ Append() error }\n",
		"capability/billing/api/contract.go": "package api\n\ntype Quoter interface{ Quote() error }\n",
		"capability/billing/order/order.go":  "package order\n\ntype Login struct{}\n",
		"capability/audit/journal/journal.go": `package journal

import "example.test/backend/capability/billing/order"

var _ order.Login
`,
	}
	wantFinding(t, runRule(t, "G2", files), "cross-domain edge")

	delete(files, "capability/audit/journal/journal.go")
	files["capability/audit/journal/journal.go"] = `package journal

import "example.test/backend/capability/billing/api"

var _ api.Quoter
`
	wantClean(t, runRule(t, "G2", files))
}

func TestG2_APIIsContractOnly(t *testing.T) {
	got := runRule(t, "G2", map[string]string{
		"capability/audit/api/contract.go": "package api\n\ntype Recorder interface{ Append() error }\n",
		"capability/audit/api/leak.go": `package api

import "example.test/backend/capability/audit/store"

var _ store.S
`,
	})
	wantFinding(t, got, "api/ contract package")
}

// 契约边（AGENTS §3.3「消费端口直接引用提供方 api DTO」/ §5）：api/ 可以
// import 另一域（capability 或 modules）的 api/ 子树；仍禁 import 另一域非
// api/ 实现包，capability 的 api/ 仍不 import modules/。
func TestG2_APIMayImportAnotherDomainsAPI(t *testing.T) {
	clean := runRule(t, "G2", map[string]string{
		"capability/billing/api/contract.go": "package api\n\ntype CommissionCreditRequest struct{}\n",
		"capability/affiliate/api/credit.go": `package api

import billingapi "example.test/backend/capability/billing/api"

type CreditRequest = billingapi.CommissionCreditRequest
`,
	})
	wantClean(t, clean)

	otherImpl := runRule(t, "G2", map[string]string{
		"capability/billing/api/contract.go":  "package api\n\ntype CommissionCreditRequest struct{}\n",
		"capability/billing/wallet/wallet.go": "package wallet\n\ntype Ledger struct{}\n",
		"capability/affiliate/api/credit.go": `package api

import "example.test/backend/capability/billing/wallet"

var _ wallet.Ledger
`,
	})
	wantFinding(t, otherImpl, "api/ contract package")

	capToModule := runRule(t, "G2", map[string]string{
		"modules/canvas/api/contract.go":     "package api\n\ntype Doc struct{}\n",
		"capability/affiliate/api/credit.go": "package api\n\nimport \"example.test/backend/modules/canvas/api\"\n\nvar _ api.Doc\n",
	})
	wantFinding(t, capToModule, "capability/ may not import")
}

func TestG2_APICannotImportAssembly(t *testing.T) {
	got := runRule(t, "G2", map[string]string{
		"capability/audit/api/contract.go": "package api\n\ntype Recorder interface{ Append() error }\n",
		"capability/audit/api/wire.go":     "package api\n\nimport \"example.test/backend/assembly\"\n\nvar _ = assembly.Wire\n",
		"assembly/wire.go":                 "package assembly\n\nfunc Wire() {}\n",
	})
	wantFinding(t, got, "api/ contract package")
}

func TestG2_APITestMayImportScriptsTooling(t *testing.T) {
	// A _test.go file in api/ may import build-time codegen tooling under
	// scripts/; that edge is test-only, not a production dependency.
	clean := runRule(t, "G2", map[string]string{
		"capability/audit/api/contract.go":      "package api\n\ntype Recorder interface{ Append() error }\n",
		"capability/audit/api/declgen_test.go":  "package api\n\nimport \"example.test/backend/scripts/tsdeclgen\"\n\nvar _ = tsdeclgen.Generate\n",
		"scripts/tsdeclgen/tsdeclgen.go":        "package tsdeclgen\n\nfunc Generate() {}\n",
	})
	wantClean(t, clean)

	// Production api/ code importing the same scripts tooling stays red.
	got := runRule(t, "G2", map[string]string{
		"capability/audit/api/contract.go": "package api\n\ntype Recorder interface{ Append() error }\n",
		"capability/audit/api/leak.go":     "package api\n\nimport \"example.test/backend/scripts/tsdeclgen\"\n\nvar _ = tsdeclgen.Generate\n",
		"scripts/tsdeclgen/tsdeclgen.go":   "package tsdeclgen\n\nfunc Generate() {}\n",
	})
	wantFinding(t, got, "api/ contract package")
}

func TestG2_DomainRootCannotReachStore(t *testing.T) {
	got := runRule(t, "G2", map[string]string{
		"capability/audit/api/contract.go": "package api\n\ntype Recorder interface{ Append() error }\n",
		"capability/audit/store/store.go":  "package store\n\ntype S struct{}\n",
		"capability/audit/module.go":       "package audit\n\nimport \"example.test/backend/capability/audit/store\"\n\nvar _ store.S\n",
	})
	wantFinding(t, got, "implementation edge")
}

func TestG2_CMDReachesOnlyAssemblyFoundationAndItself(t *testing.T) {
	files := map[string]string{
		"capability/audit/api/contract.go": "package api\n\ntype Recorder interface{ Append() error }\n",
		"assembly/wire.go":                 "package assembly\n\nfunc Wire() {}\n",
		"cmd/server/infra/x.go":            "package infra\n\ntype Cfg struct{}\n",
		"cmd/server/main.go":               "package main\n\nimport \"example.test/backend/assembly\"\n\nfunc main() { assembly.Wire() }\n",
	}
	wantClean(t, runRule(t, "G2", files))

	files["cmd/server/main.go"] = "package main\n\nimport _ \"example.test/backend/capability/audit/api\"\n\nfunc main() {}\n"
	wantFinding(t, runRule(t, "G2", files), "may not import")

	files["assembly/wire.go"] = "package assembly\n\nimport \"example.test/backend/cmd/server/infra\"\n\nfunc Wire() { _ = infra.Cfg{} }\n"
	wantFinding(t, runRule(t, "G2", files), "composition root")
}

// The architecture document allows migrations/ as a schema asset, and the
// server's boot step must apply it before assembly.BuildSlice1. The cmd branch
// of G2 therefore allows migrations/ specifically; capability implementations
// stay forbidden, as the test above pins.
func TestG2_CMDMayImportMigrationsForTheBootStep(t *testing.T) {
	files := map[string]string{
		"migrations/migrations.go": "package migrations\n\nfunc ApplyDialect() error { return nil }\n",
		"cmd/server/main.go":       "package main\n\nimport \"example.test/backend/migrations\"\n\nfunc main() { _ = migrations.ApplyDialect() }\n",
	}
	wantClean(t, runRule(t, "G2", files))

	// The allowance is narrow: a capability package imported next to migrations
	// is still reported.
	files["capability/audit/api/contract.go"] = "package api\n\ntype Recorder interface{ Append() error }\n"
	files["cmd/server/main.go"] = `package main

import (
	"example.test/backend/capability/audit/api"
	"example.test/backend/migrations"
)

func main() {
	_ = migrations.ApplyDialect()
	_ = api.Recorder(nil)
}
`
	wantFinding(t, runRule(t, "G2", files), "may not import")
}

func TestG3_PortsAreReferencedOnlyByAssemblyAndModule(t *testing.T) {
	base := map[string]string{
		"capability/audit/api/contract.go": "package api\n\ntype Recorder interface{ Append() error }\n",
		"capability/audit/api/deps.go": `package api

type Journal interface {
	Insert(entry string) error
}
`,
		"capability/audit/journal/journal.go": `package journal

import "example.test/backend/capability/audit/api"

type Deps struct {
	Inner api.Journal
}
`,
	}
	wantFinding(t, runRule(t, "G3", base), "api/deps.go")

	// The composition root is the one place allowed to name the ports.
	base["assembly/audit.go"] = `package assembly

import "example.test/backend/capability/audit/api"

func wireJournal(j api.Journal) api.Journal { return j }
`
	delete(base, "capability/audit/journal/journal.go")
	wantClean(t, runRule(t, "G3", base))
}

func TestG4_RejectsInit(t *testing.T) {
	got := runRule(t, "G4", map[string]string{"capability/audit/module.go": "package audit\n\nfunc init() {}\n"})
	wantFinding(t, got, "func init()")
}

func TestG4_RejectsMutablePackageVar(t *testing.T) {
	got := runRule(t, "G4", map[string]string{
		"capability/audit/module.go": "package audit\n\nvar registry = map[string]int{}\n",
	})
	wantFinding(t, got, "package-level mutable var")

	clean := map[string]string{
		"capability/audit/api/errors.go": "package api\n\nimport \"errors\"\n\nvar ErrGone = errors.New(\"gone\")\n",
	}
	wantClean(t, runRule(t, "G4", clean))
}

func TestG4_RejectsTwoParamNew(t *testing.T) {
	got := runRule(t, "G4", map[string]string{
		"capability/audit/module.go": "package audit\n\ntype Deps struct{}\ntype M struct{}\n\nfunc New(deps Deps, extra int) (*M, error) { return &M{}, nil }\n",
	})
	wantFinding(t, got, "one Deps parameter")
}

func TestG4_RejectsVariadicDeps(t *testing.T) {
	got := runRule(t, "G4", map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps ...Deps) (*T, error) { return &T{}, nil }\n",
	})
	wantFinding(t, got, "variadic")
}

func TestG4_RejectsSetterInjection(t *testing.T) {
	got := runRule(t, "G4", map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\ntype T struct{}\n\nfunc (t *T) SetClock(now func()) {}\n",
	})
	wantFinding(t, got, "SetClock")
}

func TestG4_FuncFieldBagOnlyObserves(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\ntype Deps struct {\n\tA func()\n\tB func()\n\tC func()\n\tD func()\n\tE func()\n}\n",
	}
	// funcs>=5 is a numeric approximation: observe only, zero Findings, for
	// capability too (no capability-only hard budget).
	obs := captureObserve(t, func() { wantClean(t, runRule(t, "G4", files)) })
	if !strings.Contains(obs, "arch: observe:") || !strings.Contains(obs, "function-typed fields") {
		t.Fatalf("expected advisory observe note for func bag, got %q", obs)
	}
}

func TestG4_HardPropertyStillFails(t *testing.T) {
	// Demoting the numeric func-bag check must not relax the real property gates.
	got := runRule(t, "G4", map[string]string{
		"capability/audit/module.go": "package audit\n\nfunc init() {}\n",
	})
	wantFinding(t, got, "func init()")
}

func TestG4_RejectsDependencyInContext(t *testing.T) {
	got := runRule(t, "G4", map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\nimport \"context\"\n\nfunc carry(ctx context.Context, v any) context.Context {\n\treturn context.WithValue(ctx, \"k\", v)\n}\n",
	})
	wantFinding(t, got, "context.WithValue")
}

func TestG4_RequestMetaCarrierMayBindContext(t *testing.T) {
	// The neutral requestmeta carrier is the only package allowed to bind
	// per-request observation metadata into context; services still arrive via
	// New(Deps), and every other package still fails the WithValue gate.
	got := runRule(t, "G4", map[string]string{
		"foundation/requestmeta/requestmeta.go": "package requestmeta\n\nimport \"context\"\n\nfunc Bind(ctx context.Context, req, trace string) context.Context {\n\treturn context.WithValue(ctx, \"k\", req)\n}\n",
	})
	wantClean(t, got)
}

func TestG4_OtherFoundationCtxCarryStillFails(t *testing.T) {
	got := runRule(t, "G4", map[string]string{
		"foundation/audit/entry.go": "package audit\n\nimport \"context\"\n\nfunc carry(ctx context.Context, v any) context.Context {\n\treturn context.WithValue(ctx, \"k\", v)\n}\n",
	})
	wantFinding(t, got, "context.WithValue")
}

func TestG5_RejectsBlacklistedDirectory(t *testing.T) {
	for _, dir := range []string{"shared", "common", "pkg", "utils", "domain", "application", "adapters", "ports"} {
		got := runRule(t, "G5", map[string]string{
			"capability/audit/" + dir + "/x.go": "package " + dir + "\n",
		})
		wantFinding(t, got, "forbidden directory")
	}
}

func TestG5_RejectsImpureFacade(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/facade.go": `package audit

import "example.test/backend/capability/audit/api"

type Recorder = api.Recorder

func Pick(ok bool) Recorder {
	if ok {
		return nil
	}
	return nil
}
`,
	})
	wantFinding(t, got, "if")
}

func TestG5_RejectsNamedFieldInFacade(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/facade.go": "package audit\n\ntype Module struct {\n\tinner any\n}\n",
	})
	wantFinding(t, got, "named struct field")
}

func TestG5_RejectsSiblingImportInSubFacade(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/keys/keys.go":       "package keys\n\ntype Key struct{}\n",
		"capability/audit/journal/journal.go": "package journal\n\nimport \"example.test/backend/capability/audit/keys\"\n\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return nil, nil }\n\ntype Deps struct{}\n\nvar _ keys.Key\n",
	})
	wantFinding(t, got, "imports sibling package")
}

func TestG5_RejectsExportedFuncOutsideFacade(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/extra.go":   "package journal\n\nfunc Normalize(s string) string { return s }\n",
	})
	wantFinding(t, got, "only <sub>.go may export functions")
}

func TestG5_RejectsSiblingInstanceInField(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/keys/keys.go":       "package keys\n\ntype Key struct{}\n",
		"capability/audit/journal/journal.go": "package journal\n\nimport \"example.test/backend/capability/audit/keys\"\n\ntype T struct {\n\tkey keys.Key\n}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n\ntype Deps struct{}\n",
	})
	wantFinding(t, got, "holds the named sibling type")
}

func TestG5_RejectsSiblingValueInDeps(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/keys/keys.go":       "package keys\n\ntype Key struct{}\n",
		"capability/audit/journal/journal.go": "package journal\n\nimport \"example.test/backend/capability/audit/keys\"\n\ntype Deps struct {\n\tKey keys.Key\n}\n\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
	})
	wantFinding(t, got, "Deps field")
}

func TestG5_RejectsIOCapabilityImportInInternal(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/api/contract.go":         "package api\n\ntype Recorder interface{ Append() error }\n",
		"capability/billing/order/order.go":        "package order\n\ntype Login struct{}\n",
		"capability/billing/order/order_test.go":   "package order\n\nimport \"testing\"\n\nfunc TestLogin(t *testing.T) {}\n",
		"capability/audit/journal/journal.go":      "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
		"capability/audit/journal/internal/logic.go": `package internal

import "example.test/backend/capability/billing/order"

var _ order.Login
`,
	})
	wantFinding(t, got, "sibling capability reached from internal")
}

func TestG5_AllowsFacadeEdgeInInternal(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/keys/keys.go":            "package keys\n\nfunc Normalize(s string) string { return s }\n",
		"capability/audit/keys/keys_test.go":       "package keys\n\nimport \"testing\"\n\nfunc TestNormalize(t *testing.T) {}\n",
		"capability/audit/journal/journal.go":      "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
		"capability/audit/journal/internal/logic.go": `package internal

import "example.test/backend/capability/audit/keys"

func run(s string) string { return keys.Normalize(s) }
`,
		"scripts/arch/dag.txt": "audit journal keys\n",
	})
	wantClean(t, got)
}

func TestG5_RejectsUndeclaredFacadeEdgeInInternal(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/keys/keys.go":            "package keys\n\nfunc Normalize(s string) string { return s }\n",
		"capability/audit/keys/keys_test.go":       "package keys\n\nimport \"testing\"\n\nfunc TestNormalize(t *testing.T) {}\n",
		"capability/audit/journal/journal.go":      "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
		"capability/audit/journal/internal/logic.go": `package internal

import "example.test/backend/capability/audit/keys"

func run(s string) string { return keys.Normalize(s) }
`,
		"scripts/arch/dag.txt": "audit other keys\n",
	})
	wantFinding(t, got, "sibling capability reached from internal")
}

func TestG5_RejectsSQLOutsideAdapter(t *testing.T) {
	// A subpackage root facade (or module/api/internal production file) must
	// not reach the driver directly: it receives the injected tx.DB port.
	got := runRule(t, "G5", map[string]string{
		"capability/audit/journal/journal.go": `package journal

import "database/sql"

type Deps struct{}
type T struct{ db *sql.DB }

func New(deps Deps) (*T, error) { return &T{db: deps.db}, nil }
`,
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
	})
	wantFinding(t, got, "non-adapter package imports database/sql")
}

func TestG5_RejectsSQLInStoreAllowsSurface(t *testing.T) {
	// The store/ transition exemption is gone: store production code now goes
	// through foundation/sqldb wrappers and the injected tx.DB port, so a bare
	// database/sql import in store/ is a finding. surface/ still owns driver
	// wiring and keeps its exemption.
	got := runRule(t, "G5", map[string]string{
		"capability/audit/store/store.go": `package store

import "database/sql"

type S struct{ conn *sql.DB }
`,
	})
	wantFinding(t, got, "non-adapter package imports database/sql")

	got = runRule(t, "G5", map[string]string{
		"capability/audit/surface/http/handler.go": `package http

import "database/sql"

var _ *sql.DB
`,
	})
	wantClean(t, got)
}

func TestG5_RejectsTransactionOutsideStore(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/journal/journal.go": `package journal

type Txer interface{ Begin() }

type T struct{}

func (t *T) Run(db Txer) { db.Begin() }
`,
	})
	wantFinding(t, got, "transaction token")
}

func TestG5_RejectsPrinting(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\nimport \"log\"\n\nfunc Run() { log.Printf(\"x\") }\n",
	})
	wantFinding(t, got, "log.Printf")

	clean := map[string]string{
		"capability/audit/journal/journal.go":      "package journal\n\nimport \"fmt\"\n\nfunc Run(err error) error { return fmt.Errorf(\"wrap: %w\", err) }\n",
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nfunc TestRun(t *testing.T) {}\n",
	}
	wantClean(t, runRule(t, "G5", clean))
}

func TestG5_RejectsEnvReads(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\nimport \"os\"\n\nfunc Limit() string { return os.Getenv(\"LIMIT\") }\n",
	})
	wantFinding(t, got, "configuration arrives through Deps")
}

func TestG5_RejectsIOInSubpackageTests(t *testing.T) {
	got := runRule(t, "G5", map[string]string{
		"capability/audit/journal/journal.go":      "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go": "package journal\n\nimport (\n\t\"database/sql\"\n\t\"testing\"\n)\n\nfunc TestX(t *testing.T) {\n\tdb, _ := sql.Open(\"x\", \"y\")\n\t_ = db\n\tt.Skip(\"needs db\")\n}\n",
	})
	wantFinding(t, got, "sql.Open")
	wantFinding(t, got, "t.Skip")
}

func TestG6_RejectsCrossDomainForeignKey(t *testing.T) {
	files := cleanModule()
	files["migrations/00001_audit.sql"] = `CREATE TABLE IF NOT EXISTS admin_audit_events (
  id TEXT PRIMARY KEY,
  user_id TEXT REFERENCES users(id)
);
`
	wantFinding(t, runRule(t, "G6", files), "cross-domain foreign keys")
}

func TestG6_RejectsUnknownTable(t *testing.T) {
	files := cleanModule()
	files["migrations/00001_audit.sql"] = "CREATE TABLE IF NOT EXISTS mystery_table (id TEXT);\n"
	wantFinding(t, runRule(t, "G6", files), "not registered")
}

func TestG6_RejectsWrongOwnerAndMissingPackage(t *testing.T) {
	files := cleanModule()
	files["capability/billing/api/contract.go"] = "package api\n\ntype Quoter interface{ Quote() error }\n"
	files["migrations/ownership.txt"] = "admin_audit_events billing\n"
	wantFinding(t, runRule(t, "G6", files), "belongs to")

	files = cleanModule()
	delete(files, "capability/audit/api/contract.go")
	delete(files, "capability/audit/api/deps.go")
	delete(files, "capability/audit/api/errors.go")
	files["migrations/00002_ghost.sql"] = "CREATE TABLE IF NOT EXISTS ghost_table (id TEXT);\n"
	files["migrations/ownership.txt"] = "admin_audit_events audit\nghost_table ghost\n"
	wantFinding(t, runRule(t, "G6", files), "neither capability/ghost nor modules/ghost exists")
}

func TestG6_RejectsDuplicatedTable(t *testing.T) {
	files := cleanModule()
	files["migrations/00002_audit.sql"] = "CREATE TABLE IF NOT EXISTS admin_audit_events (id TEXT);\n"
	wantFinding(t, runRule(t, "G6", files), "belongs to")
}

func TestG7_ListsIsolatedTargets(t *testing.T) {
	p := fixture(t, cleanModule())
	targets, err := isolatedTargets(p.FS, "")
	if err != nil {
		t.Fatalf("targets: %v", err)
	}
	joined := strings.Join(targets, ",")
	if !strings.Contains(joined, "capability/audit") || !strings.Contains(joined, "foundation/clock") {
		t.Fatalf("expected capability/audit and foundation/clock in %v", targets)
	}
	if strings.Contains(joined, "capability//") {
		t.Fatalf("unexpected empty target in %v", targets)
	}
}
