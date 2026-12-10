package architecture

import (
	"fmt"
	"sort"
)

// validateTargetSentinel keeps a decreasing target meaningful: it must be a
// non-negative count that does not exceed the number of reviewed entries in
// its own baseline. A nil target means "no sentinel yet" for historical
// baselines and is accepted for backward compatibility.
func validateTargetSentinel(target *int, entries int, label string) error {
	if target == nil {
		return nil
	}
	if *target < 0 {
		return fmt.Errorf("%s target must be non-negative", label)
	}
	if *target > entries {
		return fmt.Errorf("%s target %d exceeds %d baseline entries", label, *target, entries)
	}
	return nil
}

const (
	capabilityDependencyTargetRule         = "capability_dependency_target"
	capabilityDependencyTargetLoosenedRule = "capability_dependency_target_loosened"
	capabilityDependencyTargetLooseRule    = "capability_dependency_target_loose"
	capabilityDependencyTargetID           = "capability_dependency:target"
)

// CapabilityDependencyReport separates hard O3 findings from the advisory
// nudge that the target can be tightened after debt is cleared.
type CapabilityDependencyReport struct {
	Findings []Finding
	Warnings []Finding
}

// CheckCapabilityDependencies applies the O3 ratchet and returns only hard
// findings. Prefer CheckCapabilityDependenciesReport when advisories matter.
func CheckCapabilityDependencies(backendRoot string, baseline CapabilityDependencyBaseline) ([]Finding, error) {
	report, err := CheckCapabilityDependenciesReport(backendRoot, baseline)
	if err != nil {
		return nil, err
	}
	return report.Findings, nil
}

// CheckCapabilityDependenciesReport scans once and applies the O3 ratchet: an
// unlisted import fails, an entry whose import disappeared is stale, and the
// current count must stay at or below the target sentinel.
func CheckCapabilityDependenciesReport(backendRoot string, baseline CapabilityDependencyBaseline) (CapabilityDependencyReport, error) {
	current, err := ScanCapabilityDependencies(backendRoot)
	if err != nil {
		return CapabilityDependencyReport{}, err
	}
	allowed := make(map[string]bool, len(baseline.Allowances))
	for _, row := range baseline.Allowances {
		allowed[row.ID] = true
	}
	seen := make(map[string]bool, len(current))
	findings := []Finding{}
	warnings := []Finding{}
	for _, finding := range current {
		seen[finding.ID] = true
		if !allowed[finding.ID] {
			findings = append(findings, finding)
		}
	}
	for _, row := range baseline.Allowances {
		if !seen[row.ID] {
			findings = append(findings, Finding{
				ID: row.ID, Rule: "capability_dependency_stale", Value: 1,
				Detail: "remove the resolved capability dependency baseline entry; O3 debt may only shrink",
			})
		}
	}
	if target := baseline.Target; target != nil {
		if len(current) > *target {
			findings = append(findings, Finding{
				ID: capabilityDependencyTargetID, Rule: capabilityDependencyTargetRule,
				Value: len(current), Limit: *target,
				Detail: "O3 violations exceed the cap; clear imports or lower the debt before raising the target",
			})
		} else if len(current) < *target {
			warnings = append(warnings, Finding{
				ID: capabilityDependencyTargetID, Rule: capabilityDependencyTargetLooseRule,
				Value: len(current), Limit: *target,
				Detail: "O3 target is above the current violation count; lower the target to lock in the reduction (advisory)",
			})
		}
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].ID < findings[j].ID })
	sort.Slice(warnings, func(i, j int) bool { return warnings[i].ID < warnings[j].ID })
	return CapabilityDependencyReport{Findings: findings, Warnings: warnings}, nil
}

// compareCapabilityTarget rejects a raised or removed target. Introducing a
// target on a historical baseline that never had one is allowed exactly once.
func compareCapabilityTarget(previous, current CapabilityDependencyBaseline) []Finding {
	switch {
	case previous.Target == nil:
		return nil
	case current.Target == nil:
		return []Finding{{
			ID: capabilityDependencyTargetID, Rule: capabilityDependencyTargetLoosenedRule,
			Limit:  *previous.Target,
			Detail: "removing the O3 target would let violations grow again; lower it instead",
		}}
	case *current.Target > *previous.Target:
		return []Finding{{
			ID: capabilityDependencyTargetID, Rule: capabilityDependencyTargetLoosenedRule,
			Value: *current.Target, Limit: *previous.Target,
			Detail: "O3 target may only decrease",
		}}
	}
	return nil
}
