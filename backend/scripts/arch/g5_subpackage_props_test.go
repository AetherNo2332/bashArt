package main

import (
	"strings"
	"testing"
)

// Fixtures for the subpackage / file-level property guards. Every hard rule
// ships a "write wrong -> red, delete -> green" case: a guard without a
// negative case is indistinguishable from a disabled guard.
//
// The judgement is always a property (which layer may touch a capability,
// where a statement may live, who owns a generated artifact). No fixture and
// no rule counts lines, files, symbols, exports, interfaces or methods.

func TestG5IORoster_RedsOnRosterSiblingAndGoesGreenWhenRemoved(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go":        "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go":   "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
		"capability/audit/store/store.go":            "package store\n\ntype Rows struct{}\n",
		"capability/audit/journal/internal/logic.go": "package internal\n\nimport \"example.test/backend/capability/audit/store\"\n\nfunc read() store.Rows { return store.Rows{} }\n",
	}
	got := runRule(t, "G5-IO-ROSTER", files)
	wantFinding(t, got, "IO capability on the §7.1 roster")
	wantFinding(t, got, "capability/audit/store")

	// The roster edge belongs to G5-IO-ROSTER alone: G5 must not report the
	// same import a second time.
	for _, f := range runRule(t, "G5", files) {
		if strings.Contains(f.Detail, "capability/audit/store") {
			t.Fatalf("G5 must not report the roster edge a second time: %v", f)
		}
	}

	// Delete the offending import: the rule goes green again.
	files["capability/audit/journal/internal/logic.go"] = "package internal\n\nfunc read() string { return \"\" }\n"
	wantClean(t, runRule(t, "G5-IO-ROSTER", files))
}

func TestG5IORoster_IgnoresASiblingOutsideTheRoster(t *testing.T) {
	// A pure value sibling is a facade edge, not an IO capability: the
	// roster rule stays silent (the DAG registry owns that edge).
	files := map[string]string{
		"capability/audit/keys/keys.go":              "package keys\n\ntype Key struct{}\n",
		"capability/audit/journal/journal.go":        "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go":   "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
		"capability/audit/journal/internal/logic.go": "package internal\n\nimport \"example.test/backend/capability/audit/keys\"\n\nfunc read() keys.Key { return keys.Key{} }\n",
	}
	wantClean(t, runRule(t, "G5-IO-ROSTER", files))
}

func TestG5SubHTTP_RedsOnHTTPInSubpackageRootAndGoesGreenWhenRemoved(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": `package journal

import "net/http"

type Deps struct{}
type T struct{}

func New(deps Deps) (*T, error) { return &T{}, nil }

func client() *http.Client { return &http.Client{} }
`,
	}
	got := runRule(t, "G5-SUB-HTTP", files)
	wantFinding(t, got, "invariant subpackage root imports \"net/http\"")

	// Only the transport-neutral SameSite value is left: the file is a value
	// consumer, not an IO capability, so the rule goes green.
	files["capability/audit/journal/journal.go"] = `package journal

import "net/http"

type Deps struct{}
type T struct{}

func New(deps Deps) (*T, error) { return &T{}, nil }

func sameSite() http.SameSite { return http.SameSiteLaxMode }
`
	wantClean(t, runRule(t, "G5-SUB-HTTP", files))
}

func TestG5SubHTTP_AllowsTheSameSiteValueButNotAServer(t *testing.T) {
	// The exemption is decided by what the file does with the http package:
	// a SameSite value is a value, a server call is an egress.
	files := map[string]string{
		"capability/audit/journal/journal.go": `package journal

import "net/http"

type Cookie struct {
	SameSite http.SameSite
}

func New(deps Deps) (*Cookie, error) { return &Cookie{}, nil }
`,
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
	}
	wantClean(t, runRule(t, "G5-SUB-HTTP", files))

	files["capability/audit/journal/journal.go"] = `package journal

import "net/http"

type Cookie struct {
	SameSite http.SameSite
}

func New(deps Deps) (*Cookie, error) { return &Cookie{}, nil }

func serve() { _ = http.NewServeMux() }
`
	wantFinding(t, runRule(t, "G5-SUB-HTTP", files), "invariant subpackage root imports \"net/http\"")
}

func TestG5SQLSink_RedsOnStatementOutsideStoreAndGoesGreenWhenMoved(t *testing.T) {
	statement := "const insertSQL = `INSERT INTO admin_audit_events (id) VALUES (?)`\n"
	files := map[string]string{
		"capability/audit/journal/journal.go":      "package journal\n\n" + statement + "\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) {}\n",
	}
	got := runRule(t, "G5-SQL-SINK", files)
	wantFinding(t, got, "only store/ owns SQL statements")
	wantFinding(t, got, "INSERT INTO")

	// Move the statement into the store seam: the rule goes green.
	files["capability/audit/journal/journal.go"] = "package journal\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n"
	files["capability/audit/store/store.go"] = "package store\n\n" + statement
	wantClean(t, runRule(t, "G5-SQL-SINK", files))
}

func TestG5SQLSink_IgnoresProseAndTestFiles(t *testing.T) {
	// The rule reads string literals, not words: a prose sentence and a test
	// fixture are not statements.
	files := map[string]string{
		"capability/audit/journal/journal.go":      "package journal\n\nconst help = \"select a channel from the list and update the settings\"\n\ntype Deps struct{}\ntype T struct{}\n\nfunc New(deps Deps) (*T, error) { return &T{}, nil }\n",
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"testing\"\n\nconst q = \"SELECT id FROM admin_audit_events\"\n\nfunc TestNew(t *testing.T) {}\n",
	}
	wantClean(t, runRule(t, "G5-SQL-SINK", files))
}

func TestG5GenMark_RedsOnUnmarkedGeneratedFileAndGoesGreenWhenMarked(t *testing.T) {
	files := map[string]string{
		"capability/payment/manifests/generated.go": "package manifests\n\nfunc documents() [][]byte { return nil }\n",
	}
	got := runRule(t, "G5-GEN-MARK", files)
	wantFinding(t, got, "carries no")

	// The marker names the generator: the artifact is a generated copy of a
	// single truth, not a hand-maintained second copy.
	files["capability/payment/manifests/generated.go"] = "// Code generated by go run ./capability/payment/manifests/gen; DO NOT EDIT.\n" +
		"// Source of truth: capability/payment/manifests/*.json.\n\npackage manifests\n\nfunc documents() [][]byte { return nil }\n"
	wantClean(t, runRule(t, "G5-GEN-MARK", files))
}

// --- policysettings consumer-contract / key-source / runtime-policy guards ---

func TestG5PSAPIFreeze_RedsOnNewConsumerSurfaceAndGoesGreenWhenFrozen(t *testing.T) {
	files := map[string]string{
		"scripts/arch/guard-ledger.txt": "# === LEDGER: policysettings-consumer-legacy ===\n# stock freeze\ntype StockDTO # owner: identity; batch: B3\nconst KeyStock # owner: identity; batch: B3\n",
		"capability/policysettings/api/contract.go":       "package api\n\ntype Deps struct{}\ntype Store interface{}\ntype Values interface{}\ntype PolicysettingsSnapshot struct{}\ntype CredentialCodec interface{}\ntype KeySpec struct{}\ntype Setting struct{}\ntype KeyDescriptor struct{}\ntype StockDTO struct{}\n\nconst KeyStock = \"stock.key\"\nconst MaxSnapshotKeys = 64\n",
	}
	wantClean(t, runRule(t, "G5-PS-API-FREEZE", files))

	// A new consumer-specific type and a new constant are red until frozen.
	files["capability/policysettings/api/contract.go"] += "\ntype NewConsumerDTO struct{}\nconst KeyNewConsumer = \"new.consumer\"\n"
	got := runRule(t, "G5-PS-API-FREEZE", files)
	wantFinding(t, got, "NewConsumerDTO")
	wantFinding(t, got, "KeyNewConsumer")

	// A consumer type colliding with another api package names the collision.
	files["capability/policysettings/api/contract.go"] = "package api\n\ntype RegistrationPolicy struct{}\n"
	files["capability/identity/api/contract.go"] = "package api\n\ntype RegistrationPolicy struct{}\n"
	got = runRule(t, "G5-PS-API-FREEZE", files)
	wantFinding(t, got, "collides")
	wantFinding(t, got, "capability/identity/api")
}

func psKeySourceFixture() map[string]string {
	return map[string]string{
		"scripts/arch/guard-ledger.txt": "# === LEDGER: policysettings-key-legacy ===\n# freeze\nbuiltin foreign.key # owner: foo; batch: B3\nliteral assembly/slice1.go storage.system # legacy\n",
		"capability/foo/api/policy.go":               "package api\n\nconst KeyFoo = \"foo.key\"\n",
		"modules/bar/api/contract.go":                "package api\n\nconst SettingKeyBar = \"bar.key\"\n",
		"assembly/specs.go":                          "package assembly\n\nimport (\n\tfooapi \"example.test/backend/capability/foo/api\"\n\tbarapi \"example.test/backend/modules/bar/api\"\n\tpolicysettingsapi \"example.test/backend/capability/policysettings/api\"\n)\n\nfunc specs() []policysettingsapi.KeySpec {\n\treturn []policysettingsapi.KeySpec{\n\t\t{Key: fooapi.KeyFoo},\n\t\t{Key: barapi.SettingKeyBar},\n\t}\n}\n",
		"assembly/slice1.go":                         "package assembly\n\nconst systemKey = \"storage.system\"\n",
		"capability/policysettings/module.go":        "package policysettings\n\nfunc builtinKeySpecs() []KeySpec {\n\treturn []KeySpec{\n\t\t{Key: \"foreign.key\", Kind: \"bool\", Owner: \"foo\"},\n\t}\n}\n",
	}
}

func TestG5PSKeySource_RedsOnUnresolvedOrDuplicateKeyAndGoesGreenWhenSingle(t *testing.T) {
	files := psKeySourceFixture()
	wantClean(t, runRule(t, "G5-PS-KEY-SOURCE", files))

	// A bare literal Key with no api constant is red.
	files["assembly/specs.go"] = strings.Replace(files["assembly/specs.go"], "fooapi.KeyFoo", "\"bare.key\"", 1)
	got := runRule(t, "G5-PS-KEY-SOURCE", files)
	wantFinding(t, got, "bare.key")

	// A second declaration of the same key value is red.
	files = psKeySourceFixture()
	files["capability/foo/api/dup.go"] = "package api\n\nconst SettingKeyFooDup = \"foo.key\"\n"
	got = runRule(t, "G5-PS-KEY-SOURCE", files)
	wantFinding(t, got, "foo.key")
	wantFinding(t, got, "has 2 exported")

	// A new foreign built-in key is red until frozen.
	files = psKeySourceFixture()
	files["scripts/arch/guard-ledger.txt"] = "# === LEDGER: policysettings-key-legacy ===\n# freeze\n"
	got = runRule(t, "G5-PS-KEY-SOURCE", files)
	wantFinding(t, got, "foreign.key")
	wantFinding(t, got, "owned by")

	// A bare key literal in consumer code is red.
	files = psKeySourceFixture()
	files["capability/foo/thing/thing.go"] = "package thing\n\nconst x = \"foo.key\"\n"
	got = runRule(t, "G5-PS-KEY-SOURCE", files)
	wantFinding(t, got, "bare policysettings key literal")

	// A new storage.system literal in assembly is red until frozen.
	files = psKeySourceFixture()
	files["assembly/other.go"] = "package assembly\n\nconst k = \"storage.system\"\n"
	got = runRule(t, "G5-PS-KEY-SOURCE", files)
	wantFinding(t, got, "storage.system")
}

// The composition root is a consumer of the policy keys like any other package:
// a bare literal there is a second hand-written copy of the key value that keeps
// working after the owning constant is renamed, so it is red in every position
// (KeySpec Key, comparison, map key, read path) — not just for storage keys.
func TestG5PSKeySource_RedsOnAssemblyBareKeyLiteralAnywhere(t *testing.T) {
	files := psKeySourceFixture()
	wantClean(t, runRule(t, "G5-PS-KEY-SOURCE", files))

	// A KeySpec Key written as a literal is red even when the literal matches
	// the single api/ constant: the constant is the one source, not a lookalike.
	files["assembly/specs.go"] = strings.Replace(files["assembly/specs.go"], "fooapi.KeyFoo", "\"foo.key\"", 1)
	got := runRule(t, "G5-PS-KEY-SOURCE", files)
	wantFinding(t, got, "bare policysettings key literal")
	wantFinding(t, got, "foo.key")
	atLiteral := false
	for _, f := range got {
		if f.Path == "assembly/specs.go" && f.Line > 0 {
			atLiteral = true
		}
	}
	if !atLiteral {
		t.Fatalf("the finding must point at the KeySpec literal in assembly/specs.go, got %v", got)
	}

	// A comparison outside any KeySpec is the same second copy.
	files = psKeySourceFixture()
	files["assembly/consumer.go"] = "package assembly\n\nfunc wants(k string) bool { return k == \"bar.key\" }\n"
	wantFinding(t, runRule(t, "G5-PS-KEY-SOURCE", files), "bare policysettings key literal")

	// Freezing the stock literal keeps it green: the ledger lane is the only
	// exception and it only shrinks.
	files["scripts/arch/guard-ledger.txt"] += "literal assembly/consumer.go bar.key # legacy\n"
	wantClean(t, runRule(t, "G5-PS-KEY-SOURCE", files))
}

// The composition-root sweep covers cmd/ alongside assembly/, and the
// policysettings self package is scanned too. A bare key literal there is a
// second hand-written copy like anywhere else; only the frozen ledger lanes
// stay green.
func TestG5PSKeySource_ScansCmdRootAndPolicysettingsSelf(t *testing.T) {
	files := psKeySourceFixture()
	wantClean(t, runRule(t, "G5-PS-KEY-SOURCE", files))

	// cmd/ is a composition root: a bare foo.key literal there is red.
	files["cmd/server/main.go"] = "package main\n\nconst x = \"foo.key\"\n"
	got := runRule(t, "G5-PS-KEY-SOURCE", files)
	wantFinding(t, got, "foo.key")
	if !hasFindingPath(got, "cmd/server/main.go") {
		t.Fatalf("cmd/server/main.go must be named in a finding, got %v", got)
	}

	// Freezing the stock cmd literal in the ledger lane keeps it green.
	files = psKeySourceFixture()
	files["cmd/server/main.go"] = "package main\n\nconst x = \"foo.key\"\n"
	files["scripts/arch/guard-ledger.txt"] += "literal cmd/server/main.go foo.key # legacy\n"
	wantClean(t, runRule(t, "G5-PS-KEY-SOURCE", files))

	// The policysettings self package is scanned: a bare foreign key literal
	// outside its builtin catalogue is red.
	files = psKeySourceFixture()
	files["capability/policysettings/module.go"] += "\nconst x = \"foo.key\"\n"
	got = runRule(t, "G5-PS-KEY-SOURCE", files)
	wantFinding(t, got, "foo.key")
	if !hasFindingPath(got, "capability/policysettings/module.go") {
		t.Fatalf("capability/policysettings/module.go must be named in a finding, got %v", got)
	}
}

func hasFindingPath(got []Finding, path string) bool {
	for _, f := range got {
		if f.Path == path {
			return true
		}
	}
	return false
}

func TestG5PSRuntimeFreeze_RedsOnNewReferenceAndGoesGreenWhenFrozen(t *testing.T) {
	files := map[string]string{
		"scripts/arch/guard-ledger.txt": "# === LEDGER: runtime-policy-allowlist ===\ncapability/policysettings/module.go\n",
		"capability/policysettings/module.go":       "package policysettings\n\nfunc RuntimePolicy() {}\n",
		"assembly/workbench.go":                     "package assembly\n\nfunc timeout() { _ = RuntimePolicyView{} }\n",
	}
	got := runRule(t, "G5-PS-RUNTIME-FREEZE", files)
	wantFinding(t, got, "RuntimePolicyView")
	foundPath := false
	for _, f := range got {
		if f.Path == "assembly/workbench.go" {
			foundPath = true
		}
	}
	if !foundPath {
		t.Fatalf("the finding must name assembly/workbench.go, got %v", got)
	}
	for _, f := range got {
		if f.Path == "capability/policysettings/module.go" {
			t.Fatalf("allowlisted file must be frozen: %v", f)
		}
	}
	files["assembly/workbench.go"] = "package assembly\n"
	files["assembly/workbench_test.go"] = "package assembly\n\nfunc TestX(t *testing.T) { _ = RuntimePolicyView{} }\n"
	wantClean(t, runRule(t, "G5-PS-RUNTIME-FREEZE", files))
}

func TestG5PSConsumerIndex_RedsOnUndeclaredPairAndGoesGreenWhenFrozen(t *testing.T) {
	files := map[string]string{
		"capability/foo/api/policy.go": "package api\n\nconst KeyFoo = \"foo.enabled\"\n",
		"capability/consumer/thing/thing.go": `package thing

import fooapi "example.test/backend/capability/foo/api"

func key() string { return fooapi.KeyFoo }
`,
	}
	got := runRule(t, "G5-PS-CONSUMER-INDEX", files)
	wantFinding(t, got, "new consumer")
	wantFinding(t, got, `"capability/consumer"`)
	wantFinding(t, got, `"foo.enabled"`)

	// A test-only reference is not a production consumer relation.
	files["capability/consumer/thing/thing_test.go"] = "package thing\n\nimport fooapi \"example.test/backend/capability/foo/api\"\n\nvar _ = fooapi.KeyFoo\n"
	if got := runRule(t, "G5-PS-CONSUMER-INDEX", files); len(got) != 1 {
		t.Fatalf("test files must not add consumer pairs, got %v", got)
	}

	// Freezing the pair goes green.
	files["scripts/arch/guard-ledger.txt"] = "# === LEDGER: policysettings-consumers ===\n# freeze\nfoo.enabled capability/consumer\n"
	wantClean(t, runRule(t, "G5-PS-CONSUMER-INDEX", files))

	// A ledger line no code backs is stale: the ledger may not keep dead rows.
	files["scripts/arch/guard-ledger.txt"] = "# === LEDGER: policysettings-consumers ===\n# freeze\nfoo.enabled capability/consumer\nfoo.enabled capability/ghost\n"
	got = runRule(t, "G5-PS-CONSUMER-INDEX", files)
	wantFinding(t, got, "stale consumer")
	wantFinding(t, got, `"capability/ghost"`)
}

func TestG5AuditVocab_RedsOnBareVocabLiteralAndGoesGreenWhenConstant(t *testing.T) {
	files := map[string]string{
		"foundation/audit/audit.go": `package audit

const (
	TargetTypeIdentityUser = "identity_user"
	MetadataMethod         = "method"
)

type Entry struct {
	Action     string
	TargetType string
	Metadata   map[string]string
}
`,
		"capability/foo/api/contract.go": `package api

const ActionFooCreate = "foo.create"
const TargetTypeFoo = "foo"
`,
		"capability/foo/thing/thing.go": `package thing

import (
	auditmodel "example.test/backend/foundation/audit"
	fooapi "example.test/backend/capability/foo/api"
)

func write() auditmodel.Entry {
	return auditmodel.Entry{
		Action:     fooapi.ActionFooCreate,
		TargetType: fooapi.TargetTypeFoo,
		Metadata: map[string]string{
			auditmodel.MetadataMethod: "post",
		},
	}
}
`,
	}
	wantClean(t, runRule(t, "G5-AUDIT-VOCAB", files))

	// Bare Action / TargetType literals and a bare metadata key are red.
	files["capability/foo/thing/thing.go"] = `package thing

import (
	auditmodel "example.test/backend/foundation/audit"
)

func write() auditmodel.Entry {
	return auditmodel.Entry{
		Action:     "foo.create",
		TargetType: "foo",
		Metadata: map[string]string{
			"channel": "c",
		},
	}
}
`
	got := runRule(t, "G5-AUDIT-VOCAB", files)
	wantFinding(t, got, "foo.create")
	wantFinding(t, got, `"foo"`)
	wantFinding(t, got, "channel")

	// Freezing the stock literals in the ledger goes green again.
	files["scripts/arch/guard-ledger.txt"] = `# === LEDGER: audit-vocab-legacy ===
# stock
capability/foo/thing/thing.go Action foo.create
capability/foo/thing/thing.go TargetType foo
capability/foo/thing/thing.go Metadata channel
`
	wantClean(t, runRule(t, "G5-AUDIT-VOCAB", files))
}

// newHardRuleFixtures binds every hard rule added after the pre-subpackage
// guard set to its fixture. The meta test below fails when a new hard rule
// is registered without one.
var newHardRuleFixtures = map[string]func(*testing.T){
	"G5-IO-ROSTER":         TestG5IORoster_RedsOnRosterSiblingAndGoesGreenWhenRemoved,
	"G5-SUB-HTTP":          TestG5SubHTTP_RedsOnHTTPInSubpackageRootAndGoesGreenWhenRemoved,
	"G5-SQL-SINK":          TestG5SQLSink_RedsOnStatementOutsideStoreAndGoesGreenWhenMoved,
	"G5-GEN-MARK":          TestG5GenMark_RedsOnUnmarkedGeneratedFileAndGoesGreenWhenMarked,
	"G5-PS-API-FREEZE":     TestG5PSAPIFreeze_RedsOnNewConsumerSurfaceAndGoesGreenWhenFrozen,
	"G5-PS-KEY-SOURCE":     TestG5PSKeySource_RedsOnUnresolvedOrDuplicateKeyAndGoesGreenWhenSingle,
	"G5-PS-RUNTIME-FREEZE": TestG5PSRuntimeFreeze_RedsOnNewReferenceAndGoesGreenWhenFrozen,
	"G5-PS-CONSUMER-INDEX": TestG5PSConsumerIndex_RedsOnUndeclaredPairAndGoesGreenWhenFrozen,
	"G5-PS-WIRED-PORT":     TestG5PSWiredPort_RedsOnUnwiredKeyAndGoesGreenWhenWired,
	"G5-AUDIT-VOCAB":       TestG5AuditVocab_RedsOnBareVocabLiteralAndGoesGreenWhenConstant,
	"G5-DUP-SHAPE":         TestG5DupShape_RedsOnDuplicatedWireDTOAndGoesGreenWhenAliased,
}

// TestHardRules_EveryHardRuleHasFixture is the meta guard of the guard
// suite: a hard rule registered in rules() outside the pre-subpackage set
// must ship a "write wrong -> red, delete -> green" fixture, and that
// fixture must actually go red.
//
// The two out-of-sweep rules (G7 under --isolated, G5-DECL-STALE under --decl)
// are exempt from the in-process fixture map because their real work spawns
// builds and tests: their proof is the registry validation in
// declaration_stale_test.go and the isolated-build target list. They are still
// checked in the other direction — an id in outOfSweepRuleIDs must be a
// registered rule.
func TestHardRules_EveryHardRuleHasFixture(t *testing.T) {
	registered := map[string]bool{}
	for _, r := range rules() {
		registered[r.ID] = true
	}
	for id := range registered {
		if preSubpackageRuleIDs[id] || outOfSweepRuleIDs[id] {
			continue
		}
		fixture, ok := newHardRuleFixtures[id]
		if !ok {
			t.Errorf("hard rule %q has no fixture: add a write-wrong-red / delete-goes-green case", id)
			continue
		}
		t.Run(id, fixture)
	}
	for id := range newHardRuleFixtures {
		if !registered[id] {
			t.Errorf("fixture registered for unknown rule %q", id)
		}
	}
	for id := range outOfSweepRuleIDs {
		if !registered[id] {
			t.Errorf("out-of-sweep rule %q is not registered in rules()", id)
		}
	}
}
