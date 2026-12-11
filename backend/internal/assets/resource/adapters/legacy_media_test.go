package adapters

import (
	"encoding/json"
	"errors"
	"testing"

	"yingce/backend/internal/storage"
)

func TestNewLegacyMediaRejectsMissingPorts(t *testing.T) {
	complete := LegacyMediaDependencies{
		PersistGeneratedMedia: func(string, json.RawMessage) (json.RawMessage, error) { return nil, nil },
		ProtectTaskSecrets:    func(json.RawMessage) (json.RawMessage, error) { return nil, nil },
		PublicTaskInput:       func(string) string { return "" },
		SaveCanvasDocument:    func(string, string, json.RawMessage, json.RawMessage) error { return nil },
	}
	if _, err := NewLegacyMedia(LegacyMediaDependencies{}); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatalf("empty deps = %v, want ErrUnavailable", err)
	}
	if _, err := NewLegacyMedia(complete); err != nil {
		t.Fatalf("complete deps = %v", err)
	}
}

func TestLegacyMediaForwardsExplicitPorts(t *testing.T) {
	var persistedUser string
	var savedCanvas string
	media, err := NewLegacyMedia(LegacyMediaDependencies{
		PersistGeneratedMedia: func(userID string, raw json.RawMessage) (json.RawMessage, error) {
			persistedUser = userID
			return raw, nil
		},
		ProtectTaskSecrets: func(raw json.RawMessage) (json.RawMessage, error) { return raw, nil },
		PublicTaskInput:    func(raw string) string { return "public:" + raw },
		SaveCanvasDocument: func(_ string, id string, _, _ json.RawMessage) error {
			savedCanvas = id
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(`{"key":"value"}`)
	if _, err := media.PersistLegacyGeneratedMediaRaw("owner", raw); err != nil || persistedUser != "owner" {
		t.Fatalf("persist = (%q, %v)", persistedUser, err)
	}
	if got := media.PublicTaskInputJSON("raw"); got != "public:raw" {
		t.Fatalf("public input = %q", got)
	}
	if err := media.SaveLegacyCanvasDocument("owner", "canvas", raw, raw); err != nil || savedCanvas != "canvas" {
		t.Fatalf("save canvas = (%q, %v)", savedCanvas, err)
	}
}
