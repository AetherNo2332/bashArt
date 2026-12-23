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

// newHardRuleFixtures binds every hard rule added after the pre-subpackage
// guard set to its fixture. The meta test below fails when a new hard rule
// is registered without one.
var newHardRuleFixtures = map[string]func(*testing.T){
	"G5-IO-ROSTER": TestG5IORoster_RedsOnRosterSiblingAndGoesGreenWhenRemoved,
	"G5-SUB-HTTP":  TestG5SubHTTP_RedsOnHTTPInSubpackageRootAndGoesGreenWhenRemoved,
	"G5-SQL-SINK":  TestG5SQLSink_RedsOnStatementOutsideStoreAndGoesGreenWhenMoved,
	"G5-GEN-MARK":  TestG5GenMark_RedsOnUnmarkedGeneratedFileAndGoesGreenWhenMarked,
}

// TestHardRules_EveryHardRuleHasFixture is the meta guard of the guard
// suite: a hard rule registered in rules() outside the pre-subpackage set
// must ship a "write wrong -> red, delete -> green" fixture, and that
// fixture must actually go red.
func TestHardRules_EveryHardRuleHasFixture(t *testing.T) {
	registered := map[string]bool{}
	for _, r := range rules() {
		registered[r.ID] = true
	}
	for id := range registered {
		if preSubpackageRuleIDs[id] {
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
}
