package videoprocessing

import (
	"encoding/json"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

// ChannelModelStore reads the selected channel model row.
type ChannelModelStore interface {
	ChannelModelByKey(channelID, key string) (*model.ChannelModel, error)
}

// CapabilityNormalizer is the model owner's lossless capability wire. The codec
// stays in logicalmodel; this port only moves raw state between owners.
type CapabilityNormalizer interface {
	NormalizedChannelModelCapabilityRaw(json.RawMessage) (json.RawMessage, error)
}

// ChannelModelLookupOptions binds the processing lookup to the channel catalog,
// the protocol registry and the late-bound model owner.
type ChannelModelLookupOptions struct {
	Store      ChannelModelStore
	Registry   protocol.ProtocolRegistryPort
	Normalizer func() CapabilityNormalizer
}

// ChannelModelLookup adapts the channel catalog to ModelLookup.
type ChannelModelLookup struct{ options ChannelModelLookupOptions }

var _ ModelLookup = (*ChannelModelLookup)(nil)

func NewChannelModelLookup(options ChannelModelLookupOptions) *ChannelModelLookup {
	return &ChannelModelLookup{options: options}
}

func (h *ChannelModelLookup) ProcessingModel(channelID, key string) (ProcessingModel, error) {
	if h == nil || isNil(h.options.Store) || isNil(h.options.Registry) {
		return ProcessingModel{}, ErrRuntimeUnavailable
	}
	item, err := h.options.Store.ChannelModelByKey(channelID, key)
	if err != nil {
		return ProcessingModel{}, DeferModelLookupError(err)
	}
	if item == nil {
		return ProcessingModel{}, ErrRuntimeUnavailable
	}
	registry := h.options.Registry.ProtocolRegistry()
	if registry == nil {
		return ProcessingModel{}, ErrRuntimeUnavailable
	}
	adapter, ok := registry.Resolve(string(item.Protocol))
	if !ok {
		return ProcessingModel{}, nil
	}
	metadata := adapter.Metadata()
	selected := ProcessingModel{ProtocolID: string(item.Protocol), Name: metadata.Name, Processing: metadata.Kind.IsProcessing()}
	if !selected.Processing {
		return selected, nil
	}
	// CapabilityConfigJSON is json:"-" on the persistence record. Pass the
	// model owner's explicit state wire so normalization sees the stored config.
	raw, err := json.Marshal(struct {
		model.ChannelModel
		RuntimeState logicalmodel.StateChannelWire `json:"runtimeState"`
	}{*item, logicalmodel.StateChannelWire{Record: *item, CapabilityJSON: item.CapabilityConfigJSON}})
	if err != nil {
		return ProcessingModel{}, err
	}
	if h.options.Normalizer == nil {
		return selected, ErrRuntimeUnavailable
	}
	normalizer := h.options.Normalizer()
	if isNil(normalizer) {
		return selected, ErrRuntimeUnavailable
	}
	normalized, err := normalizer.NormalizedChannelModelCapabilityRaw(raw)
	// A processing model with invalid/missing configuration remains identified;
	// admission reports its existing actionable configuration error.
	if err != nil {
		return selected, nil
	}
	var config generation.ModelCapabilityConfig
	if err := json.Unmarshal(normalized, &config); err != nil {
		return selected, nil
	}
	selected.Video = config.Video
	return selected, nil
}
