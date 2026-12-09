package logicalmodel

import (
	"log"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

func EffectiveImageParameterSpec(spec CapabilitySpec, routes []CapabilitySpec) CapabilitySpec {
	if spec.Capability != "image" {
		return spec
	}
	sources, conflicts, order := collectRouteImageParameters(routes)
	hasContract := false
	for _, route := range routes {
		hasContract = hasContract || route.ImageParameters != nil
	}
	if !hasContract {
		return spec
	}
	result := spec
	result.ImageParameters = []protocol.ImageParameter{}
	result.Options = map[string]OptionConstraint{}
	for _, name := range order {
		if conflicts[name] {
			log.Printf("image parameter omitted because route types conflict: %s", name)
			continue
		}
		p := sources[name]
		constraint, selected := spec.Options[name]
		if !selected {
			known := false
			for _, previous := range spec.ImageParameters {
				known = known || previous.Name == name
			}
			if known {
				disabled := false
				p.Enabled = &disabled
				result.ImageParameters = append(result.ImageParameters, p)
				continue
			}
		}
		if selected {
			var ok bool
			p, ok = constrainImageParameter(p, constraint)
			if !ok {
				continue
			}
		}
		if p.Default != nil && !p.Accepts(p.Default) {
			p.Default = nil
			if len(p.Values) > 0 {
				p.Default = p.Values[0]
			}
		}
		p.Binding, p.Models, p.Encoding = "", nil, ""
		result.ImageParameters = append(result.ImageParameters, p)
	}
	result.Options = generation.ImageParameterConstraints(result.ImageParameters)
	result.ImageSize = MergeCapabilityImageSize(routes)
	if _, ok := result.Options["size"]; !ok {
		result.ImageSize = nil
	}
	return result
}

func collectRouteImageParameters(routes []CapabilitySpec) (map[string]protocol.ImageParameter, map[string]bool, []string) {
	sources := map[string]protocol.ImageParameter{}
	conflicts := map[string]bool{}
	order := []string{}
	for _, route := range routes {
		for _, p := range route.ImageParameters {
			if !p.IsEnabled() {
				continue
			}
			previous, exists := sources[p.Name]
			if !exists {
				sources[p.Name] = p
				order = append(order, p.Name)
				continue
			}
			if previous.Type != p.Type {
				conflicts[p.Name] = true
				continue
			}
			previous = mergeRouteImageParameter(previous, p, routes)
			sources[p.Name] = previous
		}
	}
	return sources, conflicts, order
}
func mergeRouteImageParameter(previous, p protocol.ImageParameter, routes []CapabilitySpec) protocol.ImageParameter {
	previous.Pricing = previous.Pricing && p.Pricing
	if len(previous.Values) > 0 && len(p.Values) > 0 {
		for _, candidate := range p.Values {
			found := false
			for _, value := range previous.Values {
				found = found || protocol.ImageParameterValuesEqual(candidate, value)
			}
			if !found {
				previous.Values = append(previous.Values, candidate)
			}
		}
	} else if p.Min != nil && p.Max != nil && previous.Min != nil && previous.Max != nil {
		minimum, maximum := min(*p.Min, *previous.Min), max(*p.Max, *previous.Max)
		candidate := OptionConstraint{Min: &minimum, Max: &maximum, Step: previous.Step}
		if OptionConstraintCovered(candidate, p.Name, routes) {
			previous.Min, previous.Max = &minimum, &maximum
		}
	}
	return previous
}
func constrainImageParameter(p protocol.ImageParameter, constraint OptionConstraint) (protocol.ImageParameter, bool) {

	if len(constraint.Values) > 0 && !IsWildcardOptionConstraint(constraint) {
		values := []any{}
		for _, value := range constraint.Values {
			if p.Accepts(generation.ImageParameterValue(p, value)) {
				values = append(values, generation.ImageParameterValue(p, value))
			}
		}
		if len(values) == 0 {
			return p, false
		}
		p.Values = values
	}
	if constraint.Min != nil && (p.Min == nil || *constraint.Min > *p.Min) {
		p.Min = constraint.Min
	}
	if constraint.Max != nil && (p.Max == nil || *constraint.Max < *p.Max) {
		p.Max = constraint.Max
	}
	if constraint.Step != nil && (p.Step == nil || *constraint.Step >= *p.Step) {
		p.Step = constraint.Step
	}
	if p.Min != nil && p.Max != nil && *p.Min > *p.Max {
		return p, false
	}
	return p, true
}
