package main

import (
	"testing"
)

// Gap 4: the uniqueness-violation predicate has one owner (foundation/sqltext).
// foundation/sqldb's IsUniqueViolation is a sanctioned pure re-export, not a
// second implementation. These fixtures prove both sides of that invariant.

func TestRules_RegisterUniqueSinkGuard(t *testing.T) {
	found := false
	for _, r := range rules() {
		if r.ID == "G5-unique-sink" {
			if r.Run == nil {
				t.Fatalf("rule %q registered without Run", r.ID)
			}
			found = true
		}
	}
	if !found {
		t.Error("rule G5-unique-sink not registered in rules()")
	}
}

func TestG5UniqueSink_AllowsSingleOwnerAndPureReexport(t *testing.T) {
	files := map[string]string{
		"foundation/sqltext/sqltext.go": `package sqltext

import "errors"

const sqlStateUniqueViolation = "23505"

func IsUniqueViolation(err error) bool {
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) && pgErr.SQLState() == sqlStateUniqueViolation {
		return true
	}
	return false
}
`,
		"foundation/sqldb/codec.go": `package sqldb

import "example.test/backend/foundation/sqltext"

func IsUniqueViolation(err error) bool {
	return sqltext.IsUniqueViolation(err)
}
`,
		"capability/identity/store/store.go": `package store

import "example.test/backend/foundation/sqldb"

func f(err error) bool { return sqldb.IsUniqueViolation(err) }
`,
	}
	wantClean(t, runUniqueSink(t, files))
}

func TestG5UniqueSink_RejectsSecondDriverCodePredicate(t *testing.T) {
	files := map[string]string{
		"capability/audit/store/store.go": `package store

func mine(err error) bool {
	if e, ok := err.(interface{ SQLState() string }); ok && e.SQLState() == "23505" {
		return true
	}
	return false
}
`,
	}
	got := runUniqueSink(t, files)
	wantFinding(t, got, "driver-code uniqueness marker")
}

func TestG5UniqueSink_RejectsNonDelegatingFacade(t *testing.T) {
	files := map[string]string{
		"foundation/sqldb/codec.go": `package sqldb

import "errors"

func IsUniqueViolation(err error) bool {
	return errors.Is(err, errBoom)
}

var errBoom = errors.New("boom")
`,
	}
	got := runUniqueSink(t, files)
	wantFinding(t, got, "pure delegation")
}

// runUniqueSink runs the unique-sink rule with the real module prefix so the
// delegation check resolves foundation/sqltext imports exactly as in production.
func runUniqueSink(t *testing.T, files map[string]string) []Finding {
	t.Helper()
	p := fixture(t, files)
	for _, r := range rules() {
		if r.ID == "G5-unique-sink" {
			return r.Run(p)
		}
	}
	t.Fatal("unique-sink rule missing")
	return nil
}
