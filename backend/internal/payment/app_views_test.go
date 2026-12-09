package payment

import (
	"bytes"
	"encoding/json"
	"testing"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

type paymentProviderViewStoreProbe struct{ StoreTxPort }

func (*paymentProviderViewStoreProbe) LatestPaymentProviderConfig(string) (*model.PaymentProviderConfig, error) {
	return nil, ErrNotFound
}

func TestAdminPaymentProviderConfigFieldsPreserveJSON(t *testing.T) {
	cases := []struct {
		name   string
		fields []protocol.ManifestField
	}{
		{name: "nil"},
		{name: "empty", fields: []protocol.ManifestField{}},
		{name: "defaults", fields: []protocol.ManifestField{
			{Name: "options", Type: "select", Label: "选项", Required: true, Secret: true, Description: "描述", Values: []string{"a", "b"}, Default: map[string]any{"nested": []any{true, false, nil, "x", float64(42)}}},
			{Name: "false", Type: "boolean", Default: false},
			{Name: "zero", Type: "number", Default: 0},
			{Name: "empty", Type: "string", Default: ""},
			{Name: "missing", Type: "string"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Exercise manifest decoding, provider projection, and view serialization.
			original, err := json.Marshal(tc.fields)
			if err != nil {
				t.Fatal(err)
			}
			manifest := json.RawMessage(`{"configuration":{"fields":` + string(original) + `}}`)
			deps := applicationProbeDeps(&paymentProviderViewStoreProbe{})
			deps.PluginManifest = func(string) (json.RawMessage, bool) { return manifest, true }
			deps.Registry, err = NewRegistry(&fakeProvider{descriptor: Descriptor{ID: "test", PluginID: "test-plugin"}})
			if err != nil {
				t.Fatal(err)
			}
			app, err := NewAppService(deps)
			if err != nil {
				t.Fatal(err)
			}
			views, err := app.AdminPaymentProviders(&model.User{ID: "admin", Role: model.UserRoleAdmin})
			if err != nil {
				t.Fatal(err)
			}
			if len(views) != 1 {
				t.Fatalf("provider count=%d", len(views))
			}
			encoded, err := json.Marshal(views[0])
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				ConfigFields json.RawMessage `json:"configFields"`
			}
			if err := json.Unmarshal(encoded, &wire); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(wire.ConfigFields, original) {
				t.Fatalf("configFields changed: got %s want %s", wire.ConfigFields, original)
			}
		})
	}
}
