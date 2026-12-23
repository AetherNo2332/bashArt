package main

import (
	"testing"
)

// The reskin guards close gap 3: the symbol-name allowlists (G5-rebind,
// G5-dialect) cannot see a copy of the rebind algorithm under a new name, a
// hand-typed dialect string, or a raw $n. Every rule is proven by a deliberate
// violation plus the controls that must stay green.

func TestRules_RegisterReskinGuards(t *testing.T) {
	want := map[string]bool{
		"G5-dialect-string": false,
		"G5-dialect-rawn":   false,
		"G5-rebind-reskin":  false,
	}
	for _, r := range rules() {
		if _, ok := want[r.ID]; ok {
			if r.Run == nil {
				t.Fatalf("rule %q registered without Run", r.ID)
			}
			want[r.ID] = true
		}
	}
	for id, seen := range want {
		if !seen {
			t.Errorf("rule %q not registered in rules()", id)
		}
	}
}

// --- G5-dialect-string ------------------------------------------------------

func TestG5DialectString_RejectsHandTypedDialectLiteral(t *testing.T) {
	got := runRule(t, "G5-dialect-string", map[string]string{
		"capability/audit/store/store.go": `package store

func pick(d string) string {
	if d == "postgres" {
		return "x"
	}
	return "y"
}
`,
	})
	wantFinding(t, got, "hand-typed dialect string")
}

func TestG5DialectString_AllowsDialectOfAndAnnotated(t *testing.T) {
	got := runRule(t, "G5-dialect-string", map[string]string{
		"capability/audit/store/store.go": `package store

import "bashart/backend/foundation/sqldb"

func pick(h any) bool { return sqldb.DialectOf(h) == sqldb.Postgres }

//arch:allow-dialect-branch: sanctioned upstream primitive
func legacy(d string) bool { return d == "postgres" }
`,
	})
	wantClean(t, got)
}

// --- G5-dialect-rawn --------------------------------------------------------

func TestG5DialectRawN_RejectsRawPlaceholderInSQL(t *testing.T) {
	got := runRule(t, "G5-dialect-rawn", map[string]string{
		"capability/audit/store/store.go": `package store

const q = "SELECT id FROM admin_audit_events WHERE actor_user_id = $1"
`,
	})
	wantFinding(t, got, "placeholder in a production SQL literal")
}

func TestG5DialectRawN_AllowsQuestionMarkAndBcryptHash(t *testing.T) {
	got := runRule(t, "G5-dialect-rawn", map[string]string{
		"capability/audit/store/store.go": "package store\n\nconst q = \"SELECT id FROM admin_audit_events WHERE actor_user_id = ?\"\n",
		"capability/identity/module.go":   "package identity\n\nconst dummy = \"$2a$10$abcdefghijabcdefghij\"\n",
		"foundation/sqltext/sqltext.go":   "package sqltext\n\nfunc Rebind() { _ = \"$1\" }\n",
	})
	wantClean(t, got)
}

// --- G5-rebind-reskin -------------------------------------------------------

func TestG5RebindReskin_RejectsRenamedRebind(t *testing.T) {
	got := runRule(t, "G5-rebind-reskin", map[string]string{
		"capability/audit/store/rewrite.go": `package store

import "strconv"

func rewrite(stmt string, n int) string {
	return stmt + "$" + strconv.Itoa(n)
}

var _ = strconv.FormatInt
`,
	})
	wantFinding(t, got, "hand-rolled placeholder rebinding")
}

func TestG5RebindReskin_AllowsSanctionedAndNonRebindCode(t *testing.T) {
	got := runRule(t, "G5-rebind-reskin", map[string]string{
		"foundation/sqltext/sqltext.go": `package sqltext

import "strconv"

func Rebind(s string, n int) string { return s + "$" + strconv.Itoa(n) }
`,
		"foundation/sqldb/codec.go":  "package sqldb\n\nimport \"bashart/backend/foundation/sqltext\"\n\nfunc f(s string) string { return sqltext.Rebind(s, \"postgres\") }\n",
		"capability/audit/module.go": "package audit\n\nimport \"strconv\"\n\nfunc f(n int) string { return \"count=\" + strconv.Itoa(n) }\n",
	})
	wantClean(t, got)
}
