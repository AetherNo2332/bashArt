package plugincenter

import (
	"encoding/json"
	"testing"
)

// The decoder is the wire helper shared by composition callers; keep it
// behavior-identical to the previous bootstrap-local helper.
func TestDecodePluginViews(t *testing.T) {
	items, err := DecodePluginViews(json.RawMessage(`[{"package":"pkg","status":"enabled"}]`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(items) != 1 || items[0].Package != "pkg" || items[0].Status != "enabled" {
		t.Fatalf("items = %+v, want one enabled pkg", items)
	}
	if _, err := DecodePluginViews(json.RawMessage(`{`)); err == nil {
		t.Fatal("malformed payload decoded without error")
	}
}
