package health

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChannelEnvelopeRetainsLargeNumbersAndNull(t *testing.T) {
	raw := json.RawMessage(`{"id":"m","unitPriceMicrocredits":9007199254740993,"capabilityConfig":{"large":9223372036854775807,"unset":null},"enabled":false,"updatedAt":"old"}`)
	merged, e := mergeChannelFields(raw, Channel{Name: "channel", Enabled: true})
	if e != nil {
		t.Fatal(e)
	}
	updated, e := setEnabledField(merged, true)
	if e != nil {
		t.Fatal(e)
	}
	s := string(updated)
	for _, text := range []string{`9007199254740993`, `9223372036854775807`, `"unset":null`, `"enabled":true`, `"updatedAt":"old"`, `"channelName":"channel"`} {
		if !strings.Contains(s, text) {
			t.Fatalf("missing %s in %s", text, s)
		}
	}
}
