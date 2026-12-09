package application

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"yingce/backend/internal/canvas/contract"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
)

// Raw entry points share the creation validator and node-default rules.
func DomainObjects(raw json.RawMessage) (json.RawMessage, error) { return cpapp.DomainObjectsRaw(raw) }
func Document(raw json.RawMessage) (json.RawMessage, error)      { return cpapp.DocumentRaw(raw) }
func AddedNode(raw json.RawMessage) (json.RawMessage, error)     { return cpapp.AddedNodeRaw(raw) }

// Both modified objects are returned explicitly; callers write them back into
// their authoritative objects rather than relying on a JSON copy's identity.
func ApplyStoryboardBindingMetadataRaw(metadata, refs json.RawMessage, bindings []contract.ReferenceBinding) (json.RawMessage, json.RawMessage, error) {
	var meta, references map[string]any
	if err := decodeBindingRaw(metadata, &meta); err != nil {
		return nil, nil, err
	}
	if err := decodeBindingRaw(refs, &references); err != nil {
		return nil, nil, err
	}
	if meta == nil {
		meta = map[string]any{}
	}
	cp.ApplyStoryboardBindingMetadata(meta, references, bindings)
	outputMeta, err := json.Marshal(meta)
	if err != nil {
		return nil, nil, err
	}
	outputRefs, err := json.Marshal(references)
	return outputMeta, outputRefs, err
}

func decodeBindingRaw(raw json.RawMessage, dst any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return err
		}
		return fmt.Errorf("unexpected trailing binding JSON value")
	}
	return nil
}
