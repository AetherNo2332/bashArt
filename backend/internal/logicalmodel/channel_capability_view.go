package logicalmodel

import "encoding/json"

// ChannelCapabilityRecordRaw restores persisted state omitted from the public
// model JSON. Both inputs are internal codec snapshots, not HTTP DTOs.
func (runtime *Runtime) ChannelCapabilityRecordRaw(record, state json.RawMessage) (json.RawMessage, error) {
	if runtime == nil {
		return nil, ErrRuntimeUnavailable
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(record, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, ErrRuntimeUnavailable
	}
	if !json.Valid(state) {
		return nil, ErrRuntimeUnavailable
	}
	fields["runtimeState"] = state
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	return runtime.NormalizedChannelModelCapabilityRaw(raw)
}
