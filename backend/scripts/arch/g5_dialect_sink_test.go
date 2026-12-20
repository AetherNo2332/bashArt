package main

import (
	"testing"
)

// The dialect-sink guards (report §5.2 G-3..G-5) are proven here with MapFS
// fixtures: every hard rule has a deliberate violation that must be reported,
// plus the controls that must stay green (sqldb whitelist, test files,
// DialectOf pass-through, pure text helpers, annotated branches).

func TestRules_RegisterDialectSinkGuards(t *testing.T) {
	want := map[string]bool{
		"G5-template": false,
		"G5-rebind":   false,
		"G5-dialect":  false,
	}
	for _, r := range rules() {
		if _, ok := want[r.ID]; ok {
			if r.Run == nil {
				t.Fatalf("rule %q is registered without a Run function", r.ID)
			}
			want[r.ID] = true
		}
	}
	for id, seen := range want {
		if !seen {
			t.Errorf("rule %q is not registered in rules()", id)
		}
	}
}

// --- G5-template: local adapter template names -------------------------------

func TestG5Template_RejectsLocalTypeFuncVar(t *testing.T) {
	cases := map[string]string{
		"capability/audit/store/store.go": "package store\n\ntype sqlTx struct{}\n",
		"capability/audit/module.go":      "package audit\n\nfunc WrapSQL() {}\n",
		"modules/project/module.go":       "package project\n\nvar sqlDB = 1\n",
		"foundation/clock/clock.go":       "package clock\n\ntype sqlDB struct{}\n",
	}
	for path, body := range cases {
		got := runRule(t, "G5-template", map[string]string{path: body})
		wantFinding(t, got, "local adapter template")
	}
}

func TestG5Template_RejectsReceiverNamedAdapterType(t *testing.T) {
	got := runRule(t, "G5-template", map[string]string{
		"capability/audit/store/store.go": `package store

type sqlDB struct{}

func (d *sqlDB) Close() {}
`,
	})
	wantFinding(t, got, "local adapter template")
}

func TestG5Template_AllowsSQLDBAdapterPackageAndTests(t *testing.T) {
	// foundation/sqldb is the one package that owns the wrapped *sql.DB/*sql.Tx
	// handle; its declarations are whitelisted. Test files are excluded too:
	// store fixtures keep their own local connection variables.
	got := runRule(t, "G5-template", map[string]string{
		"foundation/sqldb/sqldb.go": `package sqldb

type sqlTx struct{}

func WrapSQL() *sqlTx { return nil }
`,
		"capability/audit/store/store.go": `package store

type S struct{}
`,
		"capability/audit/store/store_test.go": `package store

import "testing"

func TestX(t *testing.T) {
	sqlDB := 1
	_ = sqlDB
}
`,
	})
	wantClean(t, got)
}

// --- G5-rebind: direct sqltext.Rebind call ----------------------------------

func TestG5Rebind_RejectsDirectRebind(t *testing.T) {
	got := runRule(t, "G5-rebind", map[string]string{
		"capability/audit/store/store.go": `package store

import (
	"example.test/backend/foundation/sqltext"
)

func q() string { return sqltext.Rebind("SELECT 1 WHERE id = ?", "postgres") }
`,
	})
	wantFinding(t, got, "direct sqltext.Rebind call")
}

func TestG5Rebind_AllowsPlaceholdersAndSqldbLanding(t *testing.T) {
	// Placeholders is a pure fragment constructor; sqldb itself is the legal
	// Rebind landing point (outside the capability/modules scope anyway).
	got := runRule(t, "G5-rebind", map[string]string{
		"capability/audit/store/store.go": `package store

import (
	"example.test/backend/foundation/sqltext"
)

func q(n int) string { return sqltext.Placeholders(n) }
`,
	})
	wantClean(t, got)

	got = runRule(t, "G5-rebind", map[string]string{
		"foundation/sqldb/sqldb.go": `package sqldb

import "example.test/backend/foundation/sqltext"

func q() string { return sqltext.Rebind("SELECT 1", "postgres") }
`,
	})
	wantClean(t, got)
}

// --- G5-dialect: store dialect branches ------------------------------------

func TestG5Dialect_RejectsUnannotatedDialectComparison(t *testing.T) {
	got := runRule(t, "G5-dialect", map[string]string{
		"capability/audit/store/store.go": `package store

import "example.test/backend/foundation/sqldb"

type S struct{}

func (s *S) Lock(t any) {
	d := sqldb.DialectOf(t)
	if d == sqldb.Postgres {
		_ = d
	}
}
`,
	})
	wantFinding(t, got, "branches on dialect constant")
}

func TestG5Dialect_RejectsRawForUpdateClause(t *testing.T) {
	got := runRule(t, "G5-dialect", map[string]string{
		"capability/audit/store/store.go": `package store

const selectSQL = "SELECT * FROM things WHERE id = ? FOR UPDATE"

type S struct{}
`,
	})
	wantFinding(t, got, "raw FOR UPDATE")
}

func TestG5Dialect_AllowsDialectOfPassThrough(t *testing.T) {
	// DialectOf handed to an sqldb API (LockRow/BoolArg/TimeAfter/...) is a
	// pass-through, not a branch: this must stay green.
	got := runRule(t, "G5-dialect", map[string]string{
		"capability/audit/store/store.go": `package store

import "example.test/backend/foundation/sqldb"

type S struct{}

func (s *S) Query(t any) {
	_ = sqldb.LockRow("SELECT 1", sqldb.DialectOf(t))
	_ = sqldb.BoolArg(true, sqldb.DialectOf(t))
	_ = sqldb.TimeAfter("col", sqldb.DialectOf(t))
}
`,
	})
	wantClean(t, got)
}

func TestG5Dialect_AllowsBranchAnnotatedOnTheBranch(t *testing.T) {
	got := runRule(t, "G5-dialect", map[string]string{
		"capability/audit/store/store.go": `package store

import "example.test/backend/foundation/sqldb"

type S struct{}

func (s *S) Lock(t any) {
	//arch:allow-dialect-branch: D4: Postgres-only advisory lock; SQLite has no advisory lock primitive.
	d := sqldb.DialectOf(t)
	if d == sqldb.Postgres {
		_ = d
	}
}
`,
	})
	wantClean(t, got)
}

func TestG5Dialect_AllowsBranchAnnotatedInFuncDoc(t *testing.T) {
	got := runRule(t, "G5-dialect", map[string]string{
		"capability/audit/store/store.go": `package store

import "example.test/backend/foundation/sqldb"

type S struct{}

// Lock serializes the D4 advisory lock on Postgres only.
//
//arch:allow-dialect-branch: D4: Postgres-only pg_advisory_xact_lock; SQLite serializes writers itself.
func (s *S) Lock(t any) {
	if sqldb.DialectOf(t) != sqldb.Postgres {
		return
	}
}
`,
	})
	wantClean(t, got)
}

func TestG5Dialect_AnnotationDoesNotExemptAnotherBranch(t *testing.T) {
	// A marker on one branch must not whitelist a second, unannotated branch in
	// the same function (no file-level exemption).
	got := runRule(t, "G5-dialect", map[string]string{
		"capability/audit/store/store.go": `package store

import "example.test/backend/foundation/sqldb"

type S struct{}

func (s *S) Lock(t any) {
	//arch:allow-dialect-branch: D4: Postgres-only advisory lock.
	d := sqldb.DialectOf(t)
	if d == sqldb.Postgres {
		_ = d
	}
	if d == sqldb.SQLite {
		_ = d
	}
}
`,
	})
	wantFinding(t, got, "branches on dialect constant SQLite")
}

func TestG5Dialect_IgnoresNonStoreProductionCode(t *testing.T) {
	// The dialect-branch gate applies to store/ adapters only; a comparison in
	// an invariant subpackage is out of scope here (other guards own that layer).
	got := runRule(t, "G5-dialect", map[string]string{
		"capability/audit/journal/journal.go": `package journal

import "example.test/backend/foundation/sqldb"

type T struct{}

func (t *T) Decide(d sqldb.Dialect) bool { return d == sqldb.Postgres }
`,
	})
	wantClean(t, got)
}
