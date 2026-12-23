// canvas model catalog adapter: the only assembly file that knows the
// logicalmodel published capability types. It translates the model package's
// published capability facts into canvas's own DTO so nothing external leaks
// into the canvas domain.
//
// Resolution chain: model ref (logical model id or code) -> logicalmodel
// catalog row -> active revision (capability_spec_json + default_options_json)
// -> canvas ModelCapability options. Any step that cannot be decided fails
// closed with canvasapi.ErrCapabilityUnavailable.
//
// 能力事实（支持哪些 ratio / resolution / quality / voice / maxOutputs 等）归
// logicalmodel 发布修订所有，canvas 不维护静态候选清单，只消费这里映射出的快照。
package assembly

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	logicalmodelstore "bashart/backend/capability/logicalmodel/store"
	"bashart/backend/foundation/sqldb"
	canvasapi "bashart/backend/modules/canvas/api"
)

// canvasLogicalModelReader is the narrow read edge the adapter needs:
// resolve one model ref (id or code) and its immutable revision. The
// logicalmodel store satisfies it with no audit/clock dependencies.
type canvasLogicalModelReader interface {
	Model(ctx context.Context, id string) (logicalmodelapi.LogicalModel, error)
	ModelByCode(ctx context.Context, code string) (logicalmodelapi.LogicalModel, error)
	Revision(ctx context.Context, id string) (logicalmodelapi.Revision, error)
}

// canvasModelCatalog is the real ModelCatalog used by the canvas write core.
type canvasModelCatalog struct {
	models canvasLogicalModelReader
}

var _ canvasapi.ModelCatalog = (*canvasModelCatalog)(nil)

// newCanvasModelCatalogFromHandle builds the read-only adapter from the shared
// composition-root handle. Only logicalmodel-owned catalog/revision reads are
// needed; no admin/audit/clock dependencies are involved.
func newCanvasModelCatalogFromHandle(handle *sqldb.DB) (canvasapi.ModelCatalog, error) {
	models, err := logicalmodelstore.New(logicalmodelstore.Deps{DB: handle})
	if err != nil {
		return nil, fmt.Errorf("assembly.canvas.catalog: logicalmodel store: %w", err)
	}
	return &canvasModelCatalog{models: models}, nil
}

// capabilitySpec mirrors the published logicalmodel revision capability spec
// (generation's capability promise shape). Kept local so assembly does not
// depend on the generation implementation).
type capabilitySpec struct {
	Capability  string                          `json:"capability"`
	Operations  []string                        `json:"operations"`
	Inputs      map[string]capabilityInputBound `json:"inputs,omitempty"`
	Options     map[string]capabilityOptionSpec `json:"options,omitempty"`
	Resolutions []capabilityResolutionPreset    `json:"resolutions,omitempty"`
}

type capabilityInputBound struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

type capabilityOptionSpec struct {
	Values []any    `json:"values,omitempty"`
	Min    *float64 `json:"min,omitempty"`
	Max    *float64 `json:"max,omitempty"`
	Step   *float64 `json:"step,omitempty"`
}

type capabilityResolutionPreset struct {
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Capabilities resolves one model ref to its published capability snapshot.
func (c *canvasModelCatalog) Capabilities(ctx context.Context, modelRef string) (canvasapi.ModelCapability, error) {
	modelRef = strings.TrimSpace(modelRef)
	if c == nil || c.models == nil || modelRef == "" {
		return canvasapi.ModelCapability{}, fmt.Errorf("%w: catalog not wired or empty model ref", canvasapi.ErrCapabilityUnavailable)
	}
	model, err := c.models.Model(ctx, modelRef)
	if err != nil {
		model, err = c.models.ModelByCode(ctx, modelRef)
	}
	if err != nil {
		return canvasapi.ModelCapability{}, fmt.Errorf("%w: logical model %q: %v", canvasapi.ErrCapabilityUnavailable, modelRef, err)
	}
	if !model.Enabled || model.ActiveRevisionID == "" {
		return canvasapi.ModelCapability{}, fmt.Errorf("%w: logical model %q has no active revision", canvasapi.ErrCapabilityUnavailable, modelRef)
	}
	rev, err := c.models.Revision(ctx, model.ActiveRevisionID)
	if err != nil {
		return canvasapi.ModelCapability{}, fmt.Errorf("%w: revision %q: %v", canvasapi.ErrCapabilityUnavailable, model.ActiveRevisionID, err)
	}
	var spec capabilitySpec
	if err := json.Unmarshal([]byte(rev.CapabilitySpecJSON), &spec); err != nil {
		return canvasapi.ModelCapability{}, fmt.Errorf("%w: capability spec of %q is malformed: %v", canvasapi.ErrCapabilityUnavailable, modelRef, err)
	}
	defaults := map[string]any{}
	if raw := strings.TrimSpace(rev.DefaultOptionsJSON); raw != "" && raw != "null" {
		if err := json.Unmarshal([]byte(raw), &defaults); err != nil {
			defaults = map[string]any{}
		}
	}
	mc, ok := mapModelCapability(modelRef, model.Capability, spec, defaults)
	if !ok {
		return canvasapi.ModelCapability{}, fmt.Errorf("%w: capability spec of %q is unusable", canvasapi.ErrCapabilityUnavailable, modelRef)
	}
	return mc, nil
}

// mapModelCapability maps one published capability spec onto the canvas DTO.
// Options are mapped generically: every option key the model publishes becomes
// a candidate set; canvas does not keep its own list of capability keys.
func mapModelCapability(modelRef, category string, spec capabilitySpec, defaults map[string]any) (canvasapi.ModelCapability, bool) {
	capability := strings.TrimSpace(spec.Capability)
	if capability == "" {
		capability = category
	}
	mc := canvasapi.ModelCapability{
		ModelID:    modelRef,
		Mode:       capability,
		Options:    map[string]canvasapi.ModelOptionCapability{},
		Inputs:     mapInputs(spec.Inputs),
		Operations: append([]string(nil), spec.Operations...),
	}
	for key, option := range spec.Options {
		if oc, ok := mapOptionConstraint(option, stringifyDefault(defaults[key])); ok {
			mc.Options[key] = oc
		}
	}
	// Resolutions presets are the model's published resolution candidates when
	// no explicit `resolution` option list was declared.
	if _, exists := mc.Options["resolution"]; !exists && len(spec.Resolutions) > 0 {
		values := make([]string, 0, len(spec.Resolutions))
		for _, preset := range spec.Resolutions {
			name := strings.TrimSpace(preset.Name)
			if name == "" && preset.Width > 0 && preset.Height > 0 {
				name = fmt.Sprintf("%dx%d", preset.Width, preset.Height)
			}
			if name != "" {
				values = append(values, name)
			}
		}
		if len(values) > 0 {
			oc := canvasapi.ModelOptionCapability{
				Values:  values,
				Default: stringifyDefault(defaults["resolution"]),
			}
			for _, v := range values {
				oc.Options = append(oc.Options, canvasapi.ModelOption{Value: v, Label: v})
			}
			mc.Options["resolution"] = oc
		}
	}
	if op := stringifyDefault(defaults["operation"]); op != "" {
		mc.DefaultOperation = op
	}
	if len(mc.Options) == 0 && len(mc.Operations) == 0 && inputsEmpty(mc.Inputs) {
		return canvasapi.ModelCapability{}, false
	}
	return mc, true
}

// mapOptionConstraint translates one generic option constraint; an empty or
// unusable spec is treated as unmapped (canvas then treats the key as open).
func mapOptionConstraint(option capabilityOptionSpec, def string) (canvasapi.ModelOptionCapability, bool) {
	oc := canvasapi.ModelOptionCapability{
		Values:  make([]string, 0, len(option.Values)),
		Min:     option.Min,
		Max:     option.Max,
		Step:    option.Step,
		Default: def,
	}
	seen := map[string]struct{}{}
	for _, raw := range option.Values {
		v := stringifyDefault(raw)
		if v == "" {
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		oc.Values = append(oc.Values, v)
		oc.Options = append(oc.Options, canvasapi.ModelOption{Value: v, Label: v})
	}
	if len(oc.Values) == 0 && oc.Min == nil && oc.Max == nil && oc.Step == nil && oc.Default == "" {
		return canvasapi.ModelOptionCapability{}, false
	}
	return oc, true
}

// mapInputs projects published reference bounds into canvas input facts.
// Slot bindings stay a B-class canvas business fact and are never mapped here.
func mapInputs(inputs map[string]capabilityInputBound) canvasapi.ModelInputCapability {
	in := canvasapi.ModelInputCapability{}
	for key, bound := range inputs {
		switch strings.ToLower(key) {
		case "image", "images", "reference", "references":
			if bound.Min > in.MinReferences {
				in.MinReferences = bound.Min
			}
			if bound.Max > in.MaxReferences {
				in.MaxReferences = bound.Max
			}
		}
	}
	return in
}

func inputsEmpty(in canvasapi.ModelInputCapability) bool {
	return in.MinReferences == 0 && in.MaxReferences == 0 && in.MaxBytes == 0 && in.MaxDuration == 0 && len(in.Roles) == 0
}

func stringifyDefault(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	default:
		return fmt.Sprintf("%v", x)
	}
}
