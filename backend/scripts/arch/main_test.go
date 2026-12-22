package main

import (
	"strings"
	"testing"
)

// The rule registry is the single source of truth for the guard rules:
// --list-rules and the sweep table must both be derived from it, never from a
// second hand-written id list.

// TestListRulesLines_MatchesTheRegistry proves the printed rule list is the
// registry itself.
func TestListRulesLines_MatchesTheRegistry(t *testing.T) {
	got := listRulesLines()
	registered := rules()
	if len(got) != len(registered) {
		t.Fatalf("the rule list holds %d entries, the registry holds %d", len(got), len(registered))
	}
	for i, r := range registered {
		want := r.ID + "\t" + r.Desc
		if got[i] != want {
			t.Errorf("rule %d: got %q, want %q", i, got[i], want)
		}
	}
}

// TestRuleStatus_G7IsSkippedWithoutTheIsolatedRun proves G7 never reads as
// "0 findings" when the isolated build did not run: the build spawns a build
// and a race test per package, which a static sweep must not do.
func TestRuleStatus_G7IsSkippedWithoutTheIsolatedRun(t *testing.T) {
	status := ruleStatus(ruleIsolatedBuild, 0, false)
	if !strings.Contains(status, "SKIPPED") {
		t.Errorf("G7 must be reported as SKIPPED when the isolated build did not run, got %q", status)
	}
	if status := ruleStatus(ruleIsolatedBuild, 0, true); strings.Contains(status, "SKIPPED") {
		t.Errorf("G7 must not be reported as SKIPPED when the isolated build ran, got %q", status)
	}
}

// TestRuleStatus_ReportsTheFindingCount proves the ordinary rules keep their
// count.
func TestRuleStatus_ReportsTheFindingCount(t *testing.T) {
	if status := ruleStatus("G1", 0, false); status != "0" {
		t.Errorf("expected \"0\", got %q", status)
	}
	if status := ruleStatus("G1", 2, false); !strings.Contains(status, "FINDING") {
		t.Errorf("expected the finding count, got %q", status)
	}
}

// TestScopedTargets_KeepsTheScope proves the printed target count describes
// what is really built.
func TestScopedTargets_KeepsTheScope(t *testing.T) {
	targets := []string{"capability/audit", "capability/identity", "modules/canvas"}
	got := scopedTargets(targets, "capability/audit")
	if len(got) != 1 || got[0] != "capability/audit" {
		t.Fatalf("expected only capability/audit, got %v", got)
	}
	if got := scopedTargets(targets, ""); len(got) != len(targets) {
		t.Fatalf("an empty scope keeps every target, got %v", got)
	}
}
