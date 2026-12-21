// canvas model catalog adapter: the only assembly file that knows the
// channeladmin and protocol capability types. It translates their capability
// facts into canvas's own DTO so nothing external leaks into the canvas domain.
//
// Resolution chain: modelID -> channeladmin directory (channel model Protocol)
// -> protocol.Capabilities(protocolID) -> A-class option mapping. Any step that
// cannot be decided fails closed with canvasapi.ErrCapabilityUnavailable.
package assembly

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	channeladminapi "bashart/backend/capability/channeladmin/api"
	channeladminstore "bashart/backend/capability/channeladmin/store"
	"bashart/backend/capability/protocol"
	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/foundation/sqldb"
	canvasapi "bashart/backend/modules/canvas/api"
)

// canvasChannelModelReader is the narrow read edge the adapter needs: resolve
// one channel model id to its declared Protocol. The channeladmin store
// satisfies it with no audit/clock dependencies.
type canvasChannelModelReader interface {
	ChannelModelByID(ctx context.Context, id string) (channeladminapi.ChannelModel, error)
}

// canvasModelCatalog is the real ModelCatalog used by the canvas write core.
type canvasModelCatalog struct {
	channels canvasChannelModelReader
	protocol protocol.CapabilityProvider
}

var _ canvasapi.ModelCatalog = (*canvasModelCatalog)(nil)

// newCanvasModelCatalogFromHandle builds the read-only adapter from the shared
// composition-root handle. The protocol module is constructed with no adapters
// because only its manifest-backed capability specs are consumed here.
func newCanvasModelCatalogFromHandle(handle *sqldb.DB) (canvasapi.ModelCatalog, error) {
	channels, err := channeladminstore.New(channeladminstore.Deps{DB: handle})
	if err != nil {
		return nil, fmt.Errorf("assembly.canvas.catalog: channeladmin store: %w", err)
	}
	protos, err := protocol.New(protocolapi.Deps{})
	if err != nil {
		return nil, fmt.Errorf("assembly.canvas.catalog: protocol catalog: %w", err)
	}
	return &canvasModelCatalog{channels: channels, protocol: protos}, nil
}

// Capabilities resolves one model id to its canvas capability snapshot.
func (c *canvasModelCatalog) Capabilities(ctx context.Context, modelID string) (canvasapi.ModelCapability, error) {
	modelID = strings.TrimSpace(modelID)
	if c == nil || c.channels == nil || c.protocol == nil || modelID == "" {
		return canvasapi.ModelCapability{}, fmt.Errorf("%w: catalog not wired or empty model id", canvasapi.ErrCapabilityUnavailable)
	}
	channelModel, err := c.channels.ChannelModelByID(ctx, modelID)
	if err != nil {
		return canvasapi.ModelCapability{}, fmt.Errorf("%w: channel model %q: %v", canvasapi.ErrCapabilityUnavailable, modelID, err)
	}
	protocolID := strings.TrimSpace(channelModel.Protocol)
	if protocolID == "" {
		return canvasapi.ModelCapability{}, fmt.Errorf("%w: channel model %q has no protocol", canvasapi.ErrCapabilityUnavailable, modelID)
	}
	spec := c.protocol.Capabilities(protocolID)
	if spec == nil {
		return canvasapi.ModelCapability{}, fmt.Errorf("%w: protocol %q has no capability spec", canvasapi.ErrCapabilityUnavailable, protocolID)
	}
	mc, ok := mapProtocolCapability(modelID, channelModel.Capability, spec)
	if !ok {
		return canvasapi.ModelCapability{}, fmt.Errorf("%w: protocol %q capability spec is unusable", canvasapi.ErrCapabilityUnavailable, protocolID)
	}
	return mc, nil
}

// mapProtocolCapability maps one protocol capability spec onto the canvas DTO.
// The fixed A-class keys are declared here once; all values come from the spec.
func mapProtocolCapability(modelID, category string, spec *protocolapi.CapabilitySpec) (canvasapi.ModelCapability, bool) {
	mc := canvasapi.ModelCapability{
		ModelID: modelID,
		Mode:    category,
		Options: map[string]canvasapi.ModelOptionCapability{},
	}
	fixed := []struct {
		key string
		fs  *protocolapi.FieldSpec
	}{
		{"ratio", spec.Ratios},
		{"resolution", spec.Resolutions},
		{"quality", spec.Quality},
		{"duration", spec.Durations},
		{"voice", spec.Voices},
		{"maxOutputs", spec.MaxOutputs},
	}
	for _, f := range fixed {
		if oc, ok := mapFieldSpec(f.fs); ok {
			mc.Options[f.key] = oc
		}
	}
	// size is an A-class key, but openai-image parameters.size mixes ratio
	// values with pixel dimensions. Keep only the pixel subset so a ratio value
	// never becomes a size fallback (size must not be damaged by the switch).
	if sf := spec.Parameters["size"]; sf != nil {
		if oc, ok := mapPixelSize(sf); ok {
			mc.Options["size"] = oc
		}
	}
	// The video operation selector is an operation axis, not a setting dimension.
	if op := spec.Parameters["operation"]; op != nil {
		mc.Operations = append([]string(nil), op.Values...)
		mc.DefaultOperation = stringifyDefault(op.Default)
	}
	mc.Inputs = mapInputs(spec.References)
	if len(mc.Options) == 0 && len(mc.Operations) == 0 && inputsEmpty(mc.Inputs) {
		return canvasapi.ModelCapability{}, false
	}
	return mc, true
}

// mapFieldSpec translates one declarative selector; an empty or nil spec is
// treated as unmapped (canvas then treats the key as unconstrained).
func mapFieldSpec(fs *protocolapi.FieldSpec) (canvasapi.ModelOptionCapability, bool) {
	if fs == nil {
		return canvasapi.ModelOptionCapability{}, false
	}
	oc := canvasapi.ModelOptionCapability{
		Values:   append([]string(nil), fs.Values...),
		Min:      fs.Min,
		Max:      fs.Max,
		Step:     fs.Step,
		Default:  stringifyDefault(fs.Default),
		Required: fs.Required,
	}
	for _, v := range fs.Values {
		oc.Options = append(oc.Options, canvasapi.ModelOption{Value: v, Label: v})
	}
	if len(oc.Values) == 0 && oc.Min == nil && oc.Max == nil && oc.Step == nil && oc.Default == "" && !oc.Required {
		return canvasapi.ModelOptionCapability{}, false
	}
	return oc, true
}

// mapPixelSize keeps only <width>x<height> values and forces a pixel default.
func mapPixelSize(fs *protocolapi.FieldSpec) (canvasapi.ModelOptionCapability, bool) {
	values := make([]string, 0, len(fs.Values))
	for _, v := range fs.Values {
		if isPixelSize(v) {
			values = append(values, v)
		}
	}
	if len(values) == 0 {
		return canvasapi.ModelOptionCapability{}, false
	}
	def := stringifyDefault(fs.Default)
	if !isPixelSize(def) {
		def = values[0]
	}
	oc := canvasapi.ModelOptionCapability{
		Values:   values,
		Default:  def,
		Min:      fs.Min,
		Max:      fs.Max,
		Step:     fs.Step,
		Required: fs.Required,
	}
	for _, v := range values {
		oc.Options = append(oc.Options, canvasapi.ModelOption{Value: v, Label: v})
	}
	return oc, true
}

func isPixelSize(v string) bool {
	parts := strings.Split(v, "x")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}
	for _, part := range parts {
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

// mapInputs derives reference-side constraints from the declaration; canvas
// slot bindings stay a B-class business fact and are never mapped here.
func mapInputs(refs map[string]*protocolapi.FieldSpec) canvasapi.ModelInputCapability {
	in := canvasapi.ModelInputCapability{}
	if fs := refs["minImages"]; fs != nil {
		in.MinReferences = int(numberFromDefault(fs.Default))
	}
	for _, key := range []string{"maxImages", "maxVideos", "maxAudios"} {
		if fs := refs[key]; fs != nil {
			if n := int(numberFromDefault(fs.Default)); n > in.MaxReferences {
				in.MaxReferences = n
			}
		}
	}
	for _, key := range []string{"maxImageBytes", "maxVideoBytes", "maxAudioBytes"} {
		if fs := refs[key]; fs != nil {
			if n := int64(numberFromDefault(fs.Default)); n > in.MaxBytes {
				in.MaxBytes = n
			}
		}
	}
	return in
}

func inputsEmpty(in canvasapi.ModelInputCapability) bool {
	return in.MinReferences == 0 && in.MaxReferences == 0 && in.MaxBytes == 0 && in.MaxDuration == 0 && len(in.Roles) == 0
}

func numberFromDefault(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	default:
		return 0
	}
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
