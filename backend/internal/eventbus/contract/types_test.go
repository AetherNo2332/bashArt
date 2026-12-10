package contract

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestScopeKeyIsUnambiguous(t *testing.T) {
	scopes := []Scope{
		{User: "a", Domain: "b"},
		{User: "a1", Domain: "b"},
		{User: "a|", Domain: "b"},
		{User: "a", Domain: "|b"},
		{User: "a", Domain: "b", ID: "c"},
		{User: "a", Domain: "b|1:c"},
		{User: "a", Domain: "b", ID: "c", Epoch: "d"},
	}
	seen := make(map[string]Scope, len(scopes))
	for _, scope := range scopes {
		key := scope.Key()
		if previous, exists := seen[key]; exists {
			t.Fatalf("scope key collision between %+v and %+v: %q", previous, scope, key)
		}
		seen[key] = scope
		if scope.Key() != key {
			t.Fatalf("scope key is not stable: %q vs %q", scope.Key(), key)
		}
	}
}

func TestScopeValid(t *testing.T) {
	tests := []struct {
		name  string
		scope Scope
		valid bool
	}{
		{name: "minimal", scope: Scope{User: "u", Domain: "canvas"}, valid: true},
		{name: "all fields", scope: Scope{User: "u", Domain: "canvas", ID: "c1", Epoch: "e1"}, valid: true},
		{name: "unicode", scope: Scope{User: "用户", Domain: "画布", ID: "节点一"}, valid: true},
		{name: "missing user", scope: Scope{Domain: "canvas"}, valid: false},
		{name: "missing domain", scope: Scope{User: "u"}, valid: false},
		{name: "newline", scope: Scope{User: "u\n", Domain: "canvas"}, valid: false},
		{name: "nul", scope: Scope{User: "u", Domain: "can\x00vas"}, valid: false},
		{name: "del", scope: Scope{User: "u", Domain: "canvas", ID: "x\u007f"}, valid: false},
		{name: "invalid utf8", scope: Scope{User: "u", Domain: "canvas", ID: "\xff"}, valid: false},
		{name: "at cap", scope: Scope{User: "u", Domain: "d", ID: strings.Repeat("x", 510)}, valid: true},
		{name: "over cap", scope: Scope{User: "u", Domain: "d", ID: strings.Repeat("x", 511)}, valid: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.scope.Valid(); got != test.valid {
				t.Fatalf("Valid() = %v, want %v", got, test.valid)
			}
		})
	}
}

func TestEnvelopeJSONRoundTrip(t *testing.T) {
	envelope := Envelope{
		ID:       "evt-1",
		Type:     "canvas_changed",
		Scope:    Scope{User: "user-1", Domain: "canvas", ID: "canvas-1", Epoch: "epoch-1"},
		Seq:      9,
		Revision: 4,
		Payload:  json.RawMessage(`{"changes":[{"nodeId":"n1"}]}`),
	}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	text := string(encoded)
	for _, field := range []string{`"id":"evt-1"`, `"type":"canvas_changed"`, `"seq":9`, `"revision":4`, `"payload":{"changes"`} {
		if !strings.Contains(text, field) {
			t.Fatalf("encoded envelope %s is missing %s", text, field)
		}
	}
	var decoded Envelope
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.ID != envelope.ID || decoded.Seq != envelope.Seq || decoded.Revision != envelope.Revision {
		t.Fatalf("round trip changed envelope: %+v", decoded)
	}
	if string(decoded.Payload) != string(envelope.Payload) {
		t.Fatalf("round trip changed payload: %s", decoded.Payload)
	}
}

func TestEnvelopeOmitsEmptyOptionalFields(t *testing.T) {
	encoded, err := json.Marshal(Envelope{ID: "id", Type: "type", Scope: Scope{User: "u", Domain: "d"}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	text := string(encoded)
	if strings.Contains(text, `"revision"`) || strings.Contains(text, `"payload"`) {
		t.Fatalf("optional empty fields must be omitted: %s", text)
	}
	if strings.Contains(text, `"id,omitempty"`) {
		t.Fatalf("id must always be present: %s", text)
	}
}
