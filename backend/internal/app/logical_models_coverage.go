package app

import "yingce/backend/internal/logicalmodel"

func validateProductSpecWithinRoutes(product CapabilitySpec, routeSpecs []CapabilitySpec) error {
	return logicalmodel.ValidateProductSpecWithinRoutes(product, routeSpecs)
}

func inputConstraintCovered(candidate InputConstraint, name string, routeSpecs []CapabilitySpec) bool {
	return logicalmodel.InputConstraintCovered(candidate, name, routeSpecs)
}

func optionConstraintCovered(candidate OptionConstraint, name string, routeSpecs []CapabilitySpec) bool {
	return logicalmodel.OptionConstraintCovered(candidate, name, routeSpecs)
}

func optionValueSupported(name string, value any, constraints []OptionConstraint) bool {
	return logicalmodel.OptionValueSupported(name, value, constraints)
}

func isWildcardOptionConstraint(constraint OptionConstraint) bool {
	return logicalmodel.IsWildcardOptionConstraint(constraint)
}

func continuousOptionRangeCovered(minimum float64, maximum float64, constraints []OptionConstraint) bool {
	return logicalmodel.ContinuousOptionRangeCovered(minimum, maximum, constraints)
}

func anyValues(values []string) OptionConstraint {
	return logicalmodel.AnyValues(values)
}

func boolValues(supportsTrue bool) OptionConstraint {
	return logicalmodel.BoolValues(supportsTrue)
}

func numericRange(minimum float64, maximum float64, step float64) OptionConstraint {
	return logicalmodel.NumericRange(minimum, maximum, step)
}
