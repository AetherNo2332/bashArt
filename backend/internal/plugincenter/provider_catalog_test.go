package plugincenter

import (
	"testing"
	"yingce/backend/internal/protocol"
)

type providerCatalogTestHost struct{ runtime *Runtime }

func (h providerCatalogTestHost) Plugins() []PluginView { return h.runtime.List() }
func (h providerCatalogTestHost) ProtocolRegistry() *protocol.Registry {
	return h.runtime.RegistrySnapshot()
}

func TestProviderCatalogUsesCurrentRegistrySnapshot(t *testing.T) {
	first, err := protocol.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	runtime := NewSnapshot(nil, first)
	// List uses stored raw manifest facts; supply the actual unified plugin shape.
	raw := []byte(`{"apiVersion":"yingce.plugin/v1","id":"plugin","version":"1.0.0","name":"Plugin","contributes":{"providers":[{"id":"catalog-test","label":"Test","capabilities":["image"],"scopes":["canvas"],"create":{"method":"POST","path":"/manifest"}}]}}`)
	runtime.plugins["plugin"] = Record{Raw: raw, Metadata: protocol.Metadata{ID: "plugin", Version: "1.0.0"}, Status: "enabled"}
	host := providerCatalogTestHost{runtime: runtime}
	before := ProviderCatalog(host, "canvas", "image", false)
	if len(before) != 1 || before[0].Create != "POST /manifest" {
		t.Fatalf("initial catalog: %#v", before)
	}
	second, err := protocol.NewRegistry(protocol.UnavailableAdapter{Info: protocol.Metadata{ID: "catalog-test", Version: "1.0.0", Create: "POST /create"}})
	if err != nil {
		t.Fatal(err)
	}
	runtime.SetRegistry(second)
	after := ProviderCatalog(host, "canvas", "image", false)
	if len(after) != 1 || after[0].Create != "POST /create" {
		t.Fatalf("stale registry: %#v", after)
	}
	var missing *providerCatalogTestHost
	if len(ProviderCatalog(missing, "canvas", "image", false)) != 0 {
		t.Fatal("typed nil did not close catalog")
	}
}
