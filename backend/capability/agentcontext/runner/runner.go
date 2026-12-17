// Package runner is the single context ProviderRunner: it runs providers in
// declared order, enforces the step token budget, deduplicates fragments by
// key (including keys already delivered before a restored attempt) and merges
// the accepted fragments in order. It never imports a business module and
// never authorizes: authorization belongs to each provider's own trusted port.
package runner

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"bashart/backend/capability/agentcontext/api"
)

// Deps is the immutable runner input.
type Deps struct {
	Providers   []api.Provider
	LimitTokens int
	// Seen are dedupe keys delivered before this attempt (a restored/prewarmed
	// context). A fragment with one of these keys is Omitted(duplicate).
	Seen []string
}

// T is the immutable ProviderRunner.
type T struct {
	providers []api.Provider
	limit     int
	seen      map[string]bool
}

func isNilProvider(p api.Provider) bool {
	if p == nil {
		return true
	}
	v := reflect.ValueOf(p)
	switch v.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return v.IsNil()
	}
	return false
}

// New validates the provider list and freezes it. Duplicate provider names,
// empty names, nil providers, an unknown requirement or a non-positive token
// limit all fail closed.
func New(deps Deps) (*T, error) {
	if deps.LimitTokens <= 0 {
		return nil, fmt.Errorf("%w: token limit must be positive", api.ErrInvalid)
	}
	t := &T{limit: deps.LimitTokens, seen: make(map[string]bool, len(deps.Seen))}
	names := map[string]bool{}
	for i, p := range deps.Providers {
		if isNilProvider(p) {
			return nil, fmt.Errorf("%w: provider %d is nil", api.ErrInvalid, i)
		}
		name := strings.TrimSpace(p.Name())
		if name == "" {
			return nil, fmt.Errorf("%w: provider %d has an empty name", api.ErrInvalid, i)
		}
		if names[name] {
			return nil, fmt.Errorf("%w: duplicate provider %q", api.ErrInvalid, name)
		}
		names[name] = true
		if r := p.Requirement(); r != api.Required && r != api.Optional {
			return nil, fmt.Errorf("%w: provider %q has an unknown requirement", api.ErrInvalid, name)
		}
		t.providers = append(t.providers, p)
	}
	for _, key := range deps.Seen {
		if strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("%w: empty Seen key", api.ErrInvalid)
		}
		t.seen[key] = true
	}
	return t, nil
}

func failure(provider string, index int, cause error) error {
	return &api.ProviderFailure{Provider: provider, Index: index, Err: cause}
}

// Run executes every provider in declared order. A required provider that
// errors, returns no fragments, returns an invalid fragment or exceeds the
// budget stops the step: the error carries ProviderFailure and no partial
// Result is returned. Optional failures/over-budget/duplicates are recorded in
// Omitted and the remaining providers still run.
func (t *T) Run(ctx context.Context, turn api.Turn) (api.Result, error) {
	return t.run(ctx, turn, nil)
}

// RunWithSeen runs every provider exactly like Run while additionally treating
// extraSeen keys as already delivered. It is the restored/prewarmed attempt
// path: a runner built once for a step budget can dedupe against keys that an
// earlier attempt (or an earlier step of the same run) already accepted without
// rebuilding the immutable runner. Extra keys are combined with the frozen
// Seen keys; an empty extra key fails closed with ErrInvalid.
func (t *T) RunWithSeen(ctx context.Context, turn api.Turn, extraSeen []string) (api.Result, error) {
	return t.run(ctx, turn, extraSeen)
}

func (t *T) run(ctx context.Context, turn api.Turn, extraSeen []string) (api.Result, error) {
	if t == nil {
		return api.Result{}, api.ErrInvalid
	}
	seen := make(map[string]bool, len(t.seen)+len(extraSeen))
	for k := range t.seen {
		seen[k] = true
	}
	for _, key := range extraSeen {
		if strings.TrimSpace(key) == "" {
			return api.Result{}, fmt.Errorf("%w: empty seen key", api.ErrInvalid)
		}
		seen[key] = true
	}
	result := api.Result{Fragments: []api.Fragment{}, Omitted: []api.Omitted{}, Limit: t.limit}
	used := 0

	for i, p := range t.providers {
		if err := ctx.Err(); err != nil {
			return api.Result{}, err
		}
		name := p.Name()
		required := p.Requirement() == api.Required
		fragments, err := p.Fetch(ctx, turn)
		if err != nil {
			if required {
				return api.Result{}, failure(name, i, err)
			}
			result.Omitted = append(result.Omitted, api.Omitted{Provider: name, Reason: api.ReasonOptionalError})
			continue
		}
		if len(fragments) == 0 && required {
			return api.Result{}, failure(name, i, api.ErrRequiredMissing)
		}

	fragments:
		for _, frag := range fragments {
			key := frag.Key
			if key == "" {
				key = frag.ID
			}
			if strings.TrimSpace(frag.ID) == "" || strings.TrimSpace(key) == "" || frag.Tokens < 0 {
				if required {
					return api.Result{}, failure(name, i, fmt.Errorf("%w: invalid fragment from provider %q", api.ErrInvalid, name))
				}
				result.Omitted = append(result.Omitted, api.Omitted{Provider: name, Key: key, Reason: api.ReasonOptionalError})
				break fragments
			}
			if seen[key] {
				result.Omitted = append(result.Omitted, api.Omitted{Provider: name, Key: key, Reason: api.ReasonDuplicate})
				continue
			}
			if used+frag.Tokens > t.limit {
				if required {
					return api.Result{}, failure(name, i, api.ErrBudgetExceeded)
				}
				result.Omitted = append(result.Omitted, api.Omitted{Provider: name, Key: key, Reason: api.ReasonOverBudget})
				continue
			}
			if frag.Provider == "" {
				frag.Provider = name
			}
			seen[key] = true
			used += frag.Tokens
			result.Fragments = append(result.Fragments, frag)
		}
	}

	result.Used = used
	return result, nil
}
