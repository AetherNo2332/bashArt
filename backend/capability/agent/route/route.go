// Package route builds the read-only Agent tool catalog at assembly time from
// the explicit provider list. Registration is the only write; afterwards every
// lookup and export reads immutable data. There is no init(), no global map and
// no second catalog.
package route

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"bashart/backend/foundation/toolapi"
)

// Classified registration failures. All are startup failures.
var (
	ErrDuplicateName    = errors.New("agent/route: duplicate tool name")
	ErrDuplicateVersion = errors.New("agent/route: duplicate tool name and version")
	ErrReservedName     = errors.New("agent/route: reserved tool name")
	ErrMissingExecutor  = errors.New("agent/route: missing executor")
	ErrInvalidSpec      = errors.New("agent/route: invalid tool spec")
	ErrInvalidPolicy    = errors.New("agent/route: invalid approval policy")
	ErrUnknownTool      = errors.New("agent/route: unknown tool")
)

// Deps is the complete registration input. The provider slice is only read
// during New; callers may reuse their slice afterwards.
type Deps struct {
	Providers []toolapi.Provider
}

type entry struct {
	spec     toolapi.Spec
	provider toolapi.Provider
}

// T is the immutable catalog.
type T struct {
	entries map[toolapi.Name]entry
	order   []toolapi.Name
}

func isNilProvider(p toolapi.Provider) bool {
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

func validSegment(s string) bool {
	if s == "" || len(s) > 48 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return s[0] >= 'a' && s[0] <= 'z'
}

func reservedDomain(domain string) bool {
	switch domain {
	case "agent", "system", "internal":
		return true
	}
	return false
}

// validateSpec enforces the name/shape/policy rules shared by startup and the
// offline export.
func validateSpec(s toolapi.Spec) error {
	name := string(s.Name)
	if len(name) == 0 || len(name) > 128 {
		return fmt.Errorf("%w: tool name must be 1..128 chars", ErrInvalidSpec)
	}
	segments := strings.Split(name, ".")
	if len(segments) < 3 {
		return fmt.Errorf("%w: %q must be <domain>.<resource>.<verb>", ErrInvalidSpec, name)
	}
	for _, seg := range segments {
		if !validSegment(seg) {
			return fmt.Errorf("%w: %q has an invalid name segment %q", ErrInvalidSpec, name, seg)
		}
	}
	if reservedDomain(segments[0]) {
		return fmt.Errorf("%w: %q uses reserved domain %q", ErrReservedName, name, segments[0])
	}
	if s.Version < 1 {
		return fmt.Errorf("%w: %q version must be >= 1", ErrInvalidSpec, name)
	}
	switch s.Approval {
	case toolapi.ApprovalNone, toolapi.ApprovalAlways, toolapi.ApprovalByPolicy:
	default:
		return fmt.Errorf("%w: %q has unknown approval %d", ErrInvalidPolicy, name, s.Approval)
	}
	if s.Write && s.Approval == toolapi.ApprovalNone {
		return fmt.Errorf("%w: write tool %q needs an approval policy", ErrInvalidPolicy, name)
	}
	if s.Cost.PerCall < 0 {
		return fmt.Errorf("%w: %q has a negative cost hint", ErrInvalidSpec, name)
	}
	if len(s.InputSchema) > 0 && !json.Valid(s.InputSchema) {
		return fmt.Errorf("%w: %q input_schema is not valid json", ErrInvalidSpec, name)
	}
	if len(s.OutputSchema) > 0 && !json.Valid(s.OutputSchema) {
		return fmt.Errorf("%w: %q output_schema is not valid json", ErrInvalidSpec, name)
	}
	return nil
}

func cloneSpec(s toolapi.Spec) toolapi.Spec {
	out := s
	if s.Surfaces != nil {
		out.Surfaces = append([]string(nil), s.Surfaces...)
	}
	if s.Scopes != nil {
		out.Scopes = append([]string(nil), s.Scopes...)
	}
	if s.InputSchema != nil {
		out.InputSchema = append(json.RawMessage(nil), s.InputSchema...)
	}
	if s.OutputSchema != nil {
		out.OutputSchema = append(json.RawMessage(nil), s.OutputSchema...)
	}
	return out
}

// New is the only constructor. It returns the first registration error; there
// is no partial catalog when anything is invalid.
func New(deps Deps) (*T, error) {
	t := &T{entries: make(map[toolapi.Name]entry)}
	for _, p := range deps.Providers {
		if isNilProvider(p) {
			return nil, fmt.Errorf("%w: nil provider", ErrMissingExecutor)
		}
		for _, raw := range p.Tools() {
			spec := cloneSpec(raw)
			if err := validateSpec(spec); err != nil {
				return nil, err
			}
			if existing, ok := t.entries[spec.Name]; ok {
				if existing.spec.Version == spec.Version {
					return nil, fmt.Errorf("%w: %s v%d", ErrDuplicateVersion, spec.Name, spec.Version)
				}
				return nil, fmt.Errorf("%w: %s", ErrDuplicateName, spec.Name)
			}
			t.entries[spec.Name] = entry{spec: spec, provider: p}
			t.order = append(t.order, spec.Name)
		}
	}
	sort.Slice(t.order, func(i, j int) bool { return t.order[i] < t.order[j] })
	return t, nil
}

// Catalog returns a deterministic (name-sorted) deep copy of every registered
// tool spec. Mutating the result never changes the catalog.
func (t *T) Catalog() []toolapi.Spec {
	if t == nil {
		return nil
	}
	out := make([]toolapi.Spec, 0, len(t.order))
	for _, name := range t.order {
		out = append(out, cloneSpec(t.entries[name].spec))
	}
	return out
}

// Lookup returns the frozen spec and its executor for a tool name.
func (t *T) Lookup(name toolapi.Name) (toolapi.Spec, toolapi.Provider, bool) {
	if t == nil {
		return toolapi.Spec{}, nil, false
	}
	e, ok := t.entries[name]
	if !ok {
		return toolapi.Spec{}, nil, false
	}
	return cloneSpec(e.spec), e.provider, true
}

// Resolve verifies the exact frozen version before returning the executor. A
// different version is not silently executed.
func (t *T) Resolve(name toolapi.Name, version int) (toolapi.Spec, toolapi.Provider, error) {
	spec, p, ok := t.Lookup(name)
	if !ok || spec.Version != version {
		return toolapi.Spec{}, nil, fmt.Errorf("%w: %s v%d", ErrUnknownTool, name, version)
	}
	return spec, p, nil
}

// Invoke is the single routing entry: the lookup happens first, then the owner
// provider executes. Provider failures are returned unchanged and classified
// by the owner; route does not invent a second error taxonomy.
func (t *T) Invoke(ctx context.Context, name toolapi.Name, version int, call toolapi.Call) (toolapi.Result, error) {
	spec, p, err := t.Resolve(name, version)
	if err != nil {
		return toolapi.Result{}, err
	}
	_ = spec
	if call.Name == "" {
		call.Name = name
	}
	return p.Invoke(ctx, call)
}

// SchemaVersion is the exported harness schema document version.
const SchemaVersion = "agent-tool-schema/v1"

type exportTool struct {
	Name         string           `json:"name"`
	Version      int              `json:"version"`
	InputSchema  json.RawMessage  `json:"input_schema"`
	OutputSchema json.RawMessage  `json:"output_schema,omitempty"`
	Write        bool             `json:"write"`
	Approval     string           `json:"approval"`
	Cost         toolapi.CostHint `json:"cost"`
}

type exportDocument struct {
	SchemaVersion string       `json:"schema_version"`
	Protocol      string       `json:"protocol"`
	Tools         []exportTool `json:"tools"`
}

// ExportSchema renders the catalog as deterministic bytes: sorted by name,
// two-space indented JSON, trailing newline. It never touches a database or the
// network and is the only producer of agent/harness/TOOL_SCHEMA.json.
func ExportSchema(catalog []toolapi.Spec) ([]byte, error) {
	tools := make([]exportTool, 0, len(catalog))
	for _, s := range catalog {
		if err := validateSpec(s); err != nil {
			return nil, err
		}
		tools = append(tools, exportTool{
			Name:         string(s.Name),
			Version:      s.Version,
			InputSchema:  append(json.RawMessage(nil), s.InputSchema...),
			OutputSchema: append(json.RawMessage(nil), s.OutputSchema...),
			Write:        s.Write,
			Approval:     s.Approval.String(),
			Cost:         s.Cost,
		})
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	doc := exportDocument{SchemaVersion: SchemaVersion, Protocol: "agentprotocol/v1", Tools: tools}
	body, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(body, '\n'), nil
}
