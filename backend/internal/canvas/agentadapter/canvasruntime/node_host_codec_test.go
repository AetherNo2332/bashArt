package canvasruntime

import (
	"encoding/json"
	"errors"
	"testing"

	"yingce/backend/internal/protocol"
)

type nodeCodecProjectionHost struct {
	NodeProjectionHost
	capability json.RawMessage
	parameters json.RawMessage
	err        error
	calls      int
}

func (h *nodeCodecProjectionHost) ResolveCapability(NodeModelSelection, string) (NodeGenerationCapability, error) {
	return h.capability, h.err
}

func (h *nodeCodecProjectionHost) ResolveImageParameterValues(schema, values json.RawMessage) (json.RawMessage, error) {
	h.calls++
	return h.parameters, h.err
}

func (h *nodeCodecProjectionHost) VideoAspectRatioWrite(node json.RawMessage, width, height float64) (string, error) {
	h.calls++
	return "", h.err
}

func nodeCodecSelectedNode() map[string]any {
	return map[string]any{"type": "image", "metadata": map[string]any{
		"generationSettings": map[string]any{
			"mode": "image", "modelSelection": map[string]any{"kind": "channel", "channelId": "c", "modelKey": "m"},
		},
	}}
}

func TestNodeHostCapabilityRejectsMalformedPayload(t *testing.T) {
	for _, raw := range []string{"", "null", "[]", "{", "{}", `{"Known":true,"Spec":null}`} {
		host := &nodeCodecProjectionHost{capability: json.RawMessage(raw)}
		projection := NewNodeFieldProjection(nil, host)
		if _, err := projection.generationCapability(nodeCodecSelectedNode()); err == nil {
			t.Errorf("invalid capability accepted: %q", raw)
		}
	}
	host := &nodeCodecProjectionHost{capability: json.RawMessage(`{`)}
	_, err := NewNodeFieldProjection(nil, host).generationCapability(nodeCodecSelectedNode())
	var syntax *json.SyntaxError
	if !errors.As(err, &syntax) {
		t.Fatalf("capability decode error chain lost: %v", err)
	}
}

func TestNodeHostCapabilityPreservesDeclaredValues(t *testing.T) {
	host := &nodeCodecProjectionHost{capability: json.RawMessage(`{
		"Mode":"image","Known":true,
		"Spec":{"options":{"size":{"values":["32:18"]}},"imageParameters":[{"name":"transparentBackground","label":"透明背景","type":"boolean"}]},
		"Defaults":{"transparentBackground":true}
	}`)}
	projection := NewNodeFieldProjection(nil, host)
	resolved, err := projection.generationCapability(nodeCodecSelectedNode())
	if err != nil {
		t.Fatal(err)
	}
	if !resolved.known || resolved.mode != "image" || resolved.defaults["transparentBackground"] != true ||
		len(resolved.spec.Options["size"].Values) != 1 || resolved.spec.Options["size"].Values[0] != "32:18" {
		t.Fatalf("capability changed across serialization: %#v", resolved)
	}
	if len(resolved.spec.ImageParameters) != 1 || resolved.spec.ImageParameters[0].Name != "transparentBackground" {
		t.Fatalf("image schema lost across serialization: %#v", resolved.spec.ImageParameters)
	}
}

func TestNodeHostCodecPreservesHostErrors(t *testing.T) {
	cause := errors.New("host denied")
	host := &nodeCodecProjectionHost{err: cause}
	projection := NewNodeFieldProjection(nil, host)
	if _, err := projection.generationCapability(nodeCodecSelectedNode()); !errors.Is(err, cause) {
		t.Fatalf("capability host error lost: %v", err)
	}
	if _, err := projection.resolveImageParameterValues([]protocol.ImageParameter{}, map[string]any{}); !errors.Is(err, cause) {
		t.Fatalf("parameter host error lost: %v", err)
	}
	if _, err := projection.videoAspectRatioWrite(map[string]any{"type": "video"}, 32, 18); !errors.Is(err, cause) {
		t.Fatalf("video host error lost: %v", err)
	}
}

func TestNodeHostParametersRejectInvalidWireValues(t *testing.T) {
	for _, raw := range []string{"", "null", "[]", "{", `{"value":`} {
		host := &nodeCodecProjectionHost{parameters: json.RawMessage(raw)}
		projection := NewNodeFieldProjection(nil, host)
		if _, err := projection.resolveImageParameterValues([]protocol.ImageParameter{}, map[string]any{}); err == nil {
			t.Errorf("invalid parameter result accepted: %q", raw)
		}
	}
	host := &nodeCodecProjectionHost{parameters: json.RawMessage(`{"transparentBackground":true}`)}
	projection := NewNodeFieldProjection(nil, host)
	resolved, err := projection.resolveImageParameterValues([]protocol.ImageParameter{}, map[string]any{})
	if err != nil || resolved["transparentBackground"] != true {
		t.Fatalf("parameter result changed: %#v %v", resolved, err)
	}
}

func TestNodeHostWritesRejectEncodingFailureBeforeCallingHost(t *testing.T) {
	host := &nodeCodecProjectionHost{}
	projection := NewNodeFieldProjection(nil, host)
	if _, err := projection.resolveImageParameterValues([]protocol.ImageParameter{{Default: func() {}}}, map[string]any{}); err == nil {
		t.Fatal("unencodable schema accepted")
	}
	if _, err := projection.resolveImageParameterValues([]protocol.ImageParameter{}, map[string]any{"bad": func() {}}); err == nil {
		t.Fatal("unencodable parameters accepted")
	}
	if _, err := projection.videoAspectRatioWrite(map[string]any{"bad": func() {}}, 32, 18); err == nil {
		t.Fatal("unencodable video node accepted")
	}
	if host.calls != 0 {
		t.Fatalf("encoding failure reached host: %d calls", host.calls)
	}
}

type nodeCodecModelHost struct {
	NodeModelHost
	record *NodeModelRecord
	err    error
}

func (h *nodeCodecModelHost) Resolve(string, string) (*NodeModelRecord, error) {
	return h.record, h.err
}

func (h *nodeCodecModelHost) ChannelModelByKey(string, string) (*NodeModelRecord, error) {
	return h.record, h.err
}

func TestNodeHostModelRecordRejectsIncompleteIdentity(t *testing.T) {
	for _, record := range []*NodeModelRecord{nil, {}, {ID: "m"}, {ID: "m", ChannelID: "c"}} {
		models := NewNodeModels(&nodeCodecModelHost{record: record}, nil)
		if _, err := models.Resolve("token", "image"); err == nil {
			t.Fatalf("incomplete model resolved: %#v", record)
		}
		if _, err := models.lookup("c", "m"); err == nil {
			t.Fatalf("incomplete model lookup accepted: %#v", record)
		}
	}
	cause := errors.New("model access denied")
	models := NewNodeModels(&nodeCodecModelHost{err: cause}, nil)
	if _, err := models.Resolve("token", "image"); !errors.Is(err, cause) {
		t.Fatalf("model resolution error lost: %v", err)
	}
	if _, err := models.lookup("c", "m"); !errors.Is(err, cause) {
		t.Fatalf("model lookup error lost: %v", err)
	}
	record := &NodeModelRecord{ID: "id", ChannelID: "c", ModelKey: "m", DisplayName: "visible", ChannelLabel: "route"}
	models = NewNodeModels(&nodeCodecModelHost{record: record}, nil)
	got, err := models.Resolve("token", "image")
	if err != nil || got == nil || *got != *record {
		t.Fatalf("narrow model record changed: %#v %v", got, err)
	}
}
