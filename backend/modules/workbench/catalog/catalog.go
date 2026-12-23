// axis: workbench.catalog | root: Command

// Package catalog owns the workbench tools and presets: CRUD, ordering,
// input-contract validation and reference-slot rules. It never computes a price.
package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/modules/workbench/api"
)

type store interface {
	ListTools(ctx context.Context, includeDisabled bool) ([]api.Tool, error)
	Tool(ctx context.Context, id string) (api.Tool, error)
	SaveTool(ctx context.Context, tool api.Tool, now time.Time) (api.Tool, error)
	DeleteTool(ctx context.Context, id string) error
	ListPresets(ctx context.Context, toolID string, includeDisabled bool) ([]api.Preset, error)
	Preset(ctx context.Context, id string) (api.Preset, error)
	SavePreset(ctx context.Context, preset api.Preset, now time.Time) (api.Preset, error)
	DeletePreset(ctx context.Context, id string) error
}

// Deps is the catalog facade's dependency statement.
type Deps struct {
	Store store
	Now   func() time.Time
	NewID func() (string, error)
}

// T is the catalog facade.
type T struct {
	store store
	now   func() time.Time
	newID func() (string, error)
}

// Command is one catalog mutation. Tool and Preset are inputs on save and are
// updated to the persisted row on success.
type Command struct {
	Kind   string // save_tool | delete_tool | save_preset | delete_preset
	Tool   api.Tool
	Preset api.Preset
	ID     string
	Actor  string
}

// ResolveInput asks the catalog for the active tool/preset and validates the
// caller's references against the tool's declared slots.
type ResolveInput struct {
	ToolID      string
	PresetID    string
	EnabledOnly bool
	References  []api.Reference
}

// ResolveOutput is the resolved tool contract consumed by the submission use case.
type ResolveOutput struct {
	Tool       api.Tool
	Preset     api.Preset
	References []api.Reference
	Capability string
	Operation  string
	Options    []string
}

type slot struct {
	Key      string   `json:"key"`
	Kind     string   `json:"kind"`
	Roles    []string `json:"roles,omitempty"`
	Required bool     `json:"required,omitempty"`
}

type capabilityConfig struct {
	Capability string
	Operation  string
	Options    []string
	Slots      []slot
}

// New validates and freezes the catalog dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: catalog Store, Now and NewID are required", api.ErrInvalid)
	}
	return &T{store: deps.Store, now: deps.Now, newID: deps.NewID}, nil
}

// List returns enabled or all tools in recommendation order.
func (t *T) List(ctx context.Context, includeDisabled bool) ([]api.Tool, error) {
	return t.store.ListTools(ctx, includeDisabled)
}

// Resolve loads the tool/preset and validates reference slots.
func (t *T) Resolve(ctx context.Context, input ResolveInput) (ResolveOutput, error) {
	toolID := strings.TrimSpace(input.ToolID)
	presetID := strings.TrimSpace(input.PresetID)
	if toolID == "" {
		if presetID != "" {
			return ResolveOutput{}, fmt.Errorf("%w: a preset requires a tool", api.ErrInvalid)
		}
		return ResolveOutput{References: input.References}, nil
	}
	tool, err := t.store.Tool(ctx, toolID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return ResolveOutput{}, err
		}
		return ResolveOutput{}, err
	}
	if input.EnabledOnly && !tool.Enabled {
		return ResolveOutput{}, fmt.Errorf("%w: tool %q", api.ErrDisabled, tool.ID)
	}
	config, err := parseCapability(tool.CapabilityJSON)
	if err != nil {
		return ResolveOutput{}, err
	}
	capability := strings.ToLower(strings.TrimSpace(config.Capability))
	if capability == "" {
		capability = strings.ToLower(strings.TrimSpace(tool.Kind))
	}
	if capability != strings.ToLower(strings.TrimSpace(tool.Kind)) {
		return ResolveOutput{}, fmt.Errorf("%w: tool kind and capability disagree", api.ErrInvalid)
	}
	refs, err := validateReferences(config.Slots, input.References)
	if err != nil {
		return ResolveOutput{}, err
	}
	var preset api.Preset
	if presetID != "" {
		preset, err = t.store.Preset(ctx, presetID)
		if err != nil {
			return ResolveOutput{}, err
		}
		if input.EnabledOnly && !preset.Enabled {
			return ResolveOutput{}, fmt.Errorf("%w: preset %q", api.ErrDisabled, preset.ID)
		}
		if preset.ToolID != tool.ID {
			return ResolveOutput{}, fmt.Errorf("%w: preset does not belong to the tool", api.ErrInvalid)
		}
		if strings.TrimSpace(preset.DefaultParamsJSON) == "" {
			preset.DefaultParamsJSON = "{}"
		}
		var params map[string]any
		if err := json.Unmarshal([]byte(preset.DefaultParamsJSON), &params); err != nil {
			return ResolveOutput{}, fmt.Errorf("%w: preset default params are not a JSON object", api.ErrInvalid)
		}
	}
	return ResolveOutput{Tool: tool, Preset: preset, References: refs,
		Capability: capability, Operation: strings.TrimSpace(config.Operation), Options: config.Options}, nil
}

// Apply performs one catalog mutation, validating tool/preset fields first.
func (t *T) Apply(ctx context.Context, cmd *Command) error {
	if cmd == nil {
		return fmt.Errorf("%w: nil catalog command", api.ErrInvalid)
	}
	now := t.now().UTC()
	actor := strings.TrimSpace(cmd.Actor)
	switch strings.TrimSpace(cmd.Kind) {
	case "save_tool":
		tool := cmd.Tool
		if strings.TrimSpace(tool.Name) == "" {
			return fmt.Errorf("%w: tool name is required", api.ErrInvalid)
		}
		tool.Kind = strings.ToLower(strings.TrimSpace(tool.Kind))
		if tool.Kind != "image" && tool.Kind != "video" && tool.Kind != "text" && tool.Kind != "audio" {
			return fmt.Errorf("%w: unsupported tool kind %q", api.ErrInvalid, tool.Kind)
		}
		if strings.TrimSpace(tool.CapabilityJSON) == "" {
			tool.CapabilityJSON = "{}"
		}
		if _, err := parseCapability(tool.CapabilityJSON); err != nil {
			return err
		}
		if strings.TrimSpace(tool.GuideJSON) != "" && !json.Valid([]byte(tool.GuideJSON)) {
			return fmt.Errorf("%w: guide_json is not valid JSON", api.ErrInvalid)
		}
		var existing api.Tool
		if strings.TrimSpace(tool.ID) != "" {
			if found, err := t.store.Tool(ctx, tool.ID); err == nil {
				existing = found
			} else if !errors.Is(err, api.ErrNotFound) {
				return err
			}
		}
		if strings.TrimSpace(tool.ID) == "" {
			id, err := t.newID()
			if err != nil {
				return err
			}
			tool.ID = id
		}
		if existing.ID != "" {
			tool.Version = existing.Version + 1
			tool.CreatedAt, tool.CreatedBy = existing.CreatedAt, existing.CreatedBy
		} else {
			tool.Version = 1
			tool.CreatedAt, tool.CreatedBy = now, actor
		}
		tool.UpdatedAt, tool.UpdatedBy = now, actor
		saved, err := t.store.SaveTool(ctx, tool, now)
		if err != nil {
			return err
		}
		cmd.Tool = saved
		return nil
	case "delete_tool":
		id := strings.TrimSpace(cmd.ID)
		if id == "" {
			return fmt.Errorf("%w: tool id is required", api.ErrInvalid)
		}
		return t.store.DeleteTool(ctx, id)
	case "save_preset":
		preset := cmd.Preset
		preset.ToolID = strings.TrimSpace(preset.ToolID)
		if preset.ToolID == "" || strings.TrimSpace(preset.Name) == "" {
			return fmt.Errorf("%w: preset tool_id and name are required", api.ErrInvalid)
		}
		if _, err := t.store.Tool(ctx, preset.ToolID); err != nil {
			return err
		}
		if strings.TrimSpace(preset.DefaultParamsJSON) == "" {
			preset.DefaultParamsJSON = "{}"
		}
		var params map[string]any
		if err := json.Unmarshal([]byte(preset.DefaultParamsJSON), &params); err != nil {
			return fmt.Errorf("%w: preset default params are not a JSON object", api.ErrInvalid)
		}
		var existing api.Preset
		if strings.TrimSpace(preset.ID) != "" {
			if found, err := t.store.Preset(ctx, preset.ID); err == nil {
				existing = found
			} else if !errors.Is(err, api.ErrNotFound) {
				return err
			}
		}
		if strings.TrimSpace(preset.ID) == "" {
			id, err := t.newID()
			if err != nil {
				return err
			}
			preset.ID = id
		}
		if existing.ID != "" {
			preset.Version = existing.Version + 1
			preset.CreatedAt, preset.CreatedBy = existing.CreatedAt, existing.CreatedBy
		} else {
			preset.Version = 1
			preset.CreatedAt, preset.CreatedBy = now, actor
		}
		preset.UpdatedAt, preset.UpdatedBy = now, actor
		saved, err := t.store.SavePreset(ctx, preset, now)
		if err != nil {
			return err
		}
		cmd.Preset = saved
		return nil
	case "delete_preset":
		id := strings.TrimSpace(cmd.ID)
		if id == "" {
			return fmt.Errorf("%w: preset id is required", api.ErrInvalid)
		}
		return t.store.DeletePreset(ctx, id)
	default:
		return fmt.Errorf("%w: unknown catalog command %q", api.ErrInvalid, cmd.Kind)
	}
}

func parseCapability(raw string) (capabilityConfig, error) {
	if strings.TrimSpace(raw) == "" {
		raw = "{}"
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return capabilityConfig{}, fmt.Errorf("%w: capability_json is not a JSON object", api.ErrInvalid)
	}
	var cfg capabilityConfig
	if value, ok := root["capability"]; ok {
		if err := json.Unmarshal(value, &cfg.Capability); err != nil {
			return capabilityConfig{}, fmt.Errorf("%w: capability must be a string", api.ErrInvalid)
		}
	}
	if value, ok := root["operation"]; ok {
		if err := json.Unmarshal(value, &cfg.Operation); err != nil {
			return capabilityConfig{}, fmt.Errorf("%w: operation must be a string", api.ErrInvalid)
		}
	}
	if value, ok := root["options"]; ok {
		if err := json.Unmarshal(value, &cfg.Options); err != nil {
			return capabilityConfig{}, fmt.Errorf("%w: options must be a string array", api.ErrInvalid)
		}
	}
	slotRaw, ok := root["reference_slots"]
	if !ok {
		slotRaw, ok = root["referenceSlots"]
	}
	if ok {
		if err := json.Unmarshal(slotRaw, &cfg.Slots); err != nil {
			return capabilityConfig{}, fmt.Errorf("%w: reference slots are malformed", api.ErrInvalid)
		}
	}
	for i := range cfg.Slots {
		cfg.Slots[i].Key = strings.TrimSpace(cfg.Slots[i].Key)
		cfg.Slots[i].Kind = strings.ToLower(strings.TrimSpace(cfg.Slots[i].Kind))
		if cfg.Slots[i].Key == "" || (cfg.Slots[i].Kind != "image" && cfg.Slots[i].Kind != "video" && cfg.Slots[i].Kind != "audio") {
			return capabilityConfig{}, fmt.Errorf("%w: every reference slot needs a key and a media kind", api.ErrInvalid)
		}
		for j := range cfg.Slots[i].Roles {
			cfg.Slots[i].Roles[j] = normalizeRole(cfg.Slots[i].Roles[j])
		}
	}
	return cfg, nil
}

func validateReferences(slots []slot, refs []api.Reference) ([]api.Reference, error) {
	out := make([]api.Reference, 0, len(refs))
	if len(refs) > 20 {
		return nil, fmt.Errorf("%w: too many references", api.ErrInvalid)
	}
	used := make([]bool, len(slots))
	seenFrame := map[string]bool{}
	for _, ref := range refs {
		ref.ResourceID = strings.TrimSpace(ref.ResourceID)
		ref.Kind = strings.ToLower(strings.TrimSpace(ref.Kind))
		ref.Role = normalizeRole(ref.Role)
		ref.SlotKey = strings.TrimSpace(ref.SlotKey)
		if ref.ResourceID == "" || (ref.Kind != "image" && ref.Kind != "video" && ref.Kind != "audio") {
			return nil, fmt.Errorf("%w: reference id and media kind are required", api.ErrInvalid)
		}
		matched := -1
		for i, candidate := range slots {
			if candidate.Kind != ref.Kind {
				continue
			}
			if ref.SlotKey != "" && candidate.Key != ref.SlotKey {
				continue
			}
			if ref.SlotKey == "" && len(candidate.Roles) > 0 && !contains(candidate.Roles, ref.Role) {
				continue
			}
			matched = i
			break
		}
		if matched < 0 {
			return nil, fmt.Errorf("%w: reference slot is not accepted by the tool", api.ErrInvalid)
		}
		if ref.Role == "first_frame" || ref.Role == "last_frame" {
			if seenFrame[ref.Role] {
				return nil, fmt.Errorf("%w: only one %s reference is allowed", api.ErrInvalid, ref.Role)
			}
			seenFrame[ref.Role] = true
		}
		used[matched] = true
		out = append(out, ref)
	}
	for i, candidate := range slots {
		if candidate.Required && !used[i] {
			return nil, fmt.Errorf("%w: required reference slot %q is missing", api.ErrInvalid, candidate.Key)
		}
	}
	return out, nil
}

func normalizeRole(role string) string {
	value := strings.ToLower(strings.TrimSpace(role))
	value = strings.ReplaceAll(value, "-", "_")
	if value == "" {
		return "reference"
	}
	return value
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
