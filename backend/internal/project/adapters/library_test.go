package adapters

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
)

type fakeCharacterCardOwner struct {
	card  projectapp.CharacterCardSummary
	err   error
	user  string
	asset *model.Asset
}

func (o *fakeCharacterCardOwner) CharacterCard(userID string, asset *model.Asset) (projectapp.CharacterCardSummary, error) {
	o.user, o.asset = userID, asset
	return o.card, o.err
}

func TestLibraryProjectionWithoutOwnerReturnsRaw(t *testing.T) {
	raw := json.RawMessage(`{"data":{"name":"hero"}}`)
	projection := NewLibraryProjection(nil)
	if got := projection.CharacterPayload("owner", model.Asset{ID: "asset"}, raw); string(got) != string(raw) {
		t.Fatalf("payload = %s, want the original payload", got)
	}
}

func TestLibraryProjectionMergesCharacterCard(t *testing.T) {
	owner := &fakeCharacterCardOwner{card: projectapp.CharacterCardSummary{
		Version:      2,
		Definition:   json.RawMessage(`{"name":"hero"}`),
		VisualStatus: "ready",
		VoiceStatus:  "ready",
		Representations: []projectapp.CharacterRepresentationSummary{
			{Role: "front", ResourceID: "front-resource"},
			{Role: "primary", ResourceID: "primary-resource"},
		},
		Voice: &projectapp.CharacterVoiceSummary{Profile: projectapp.VoiceProfileSummary{Name: "Alloy", SampleResourceID: "voice-resource"}},
	}}
	projection := NewLibraryProjection(owner)
	raw := json.RawMessage(`{"data":{"name":"hero","kind":"character"}}`)
	got := projection.CharacterPayload("owner-1", model.Asset{ID: "asset-1"}, raw)
	var payload struct {
		Data struct {
			Name                  string          `json:"name"`
			Kind                  string          `json:"kind"`
			Definition            json.RawMessage `json:"definition"`
			Version               int             `json:"version"`
			VisualStatus          string          `json:"visualStatus"`
			VoiceStatus           string          `json:"voiceStatus"`
			CoverStorageKey       string          `json:"coverStorageKey"`
			VoiceName             string          `json:"voiceName"`
			VoiceSampleStorageKey string          `json:"voiceSampleStorageKey"`
		} `json:"data"`
	}
	if err := json.Unmarshal(got, &payload); err != nil {
		t.Fatalf("decode merged payload: %v", err)
	}
	data := payload.Data
	if data.Name != "hero" || data.Kind != "character" {
		t.Fatalf("existing fields changed: %+v", data)
	}
	if data.Version != 2 || data.VisualStatus != "ready" || data.VoiceStatus != "ready" {
		t.Fatalf("card fields = %+v", data)
	}
	if data.CoverStorageKey != "resource:primary-resource" {
		t.Fatalf("cover = %q, want the primary representation", data.CoverStorageKey)
	}
	if data.VoiceName != "Alloy" || data.VoiceSampleStorageKey != "resource:voice-resource" {
		t.Fatalf("voice fields = %+v", data)
	}
	if string(data.Definition) != `{"name":"hero"}` {
		t.Fatalf("definition = %s", data.Definition)
	}
	if owner.user != "owner-1" || owner.asset == nil || owner.asset.ID != "asset-1" {
		t.Fatalf("owner saw user %q asset %+v", owner.user, owner.asset)
	}
}

func TestLibraryProjectionInvalidPayloadReturnsRaw(t *testing.T) {
	projection := NewLibraryProjection(&fakeCharacterCardOwner{})
	raw := json.RawMessage(`not-json`)
	if got := projection.CharacterPayload("owner", model.Asset{}, raw); string(got) != string(raw) {
		t.Fatalf("payload = %s, want the original payload", got)
	}
}

func TestCharacterCoverResourceIDPrefersTurnaroundSheet(t *testing.T) {
	card := projectapp.CharacterCardSummary{Representations: []projectapp.CharacterRepresentationSummary{
		{Role: "front", ResourceID: "front"},
		{Role: "primary", ResourceID: "primary"},
		{Role: "turnaround_sheet", ResourceID: "turnaround"},
	}}
	if got := characterCoverResourceID(card); got != "turnaround" {
		t.Fatalf("cover = %q, want turnaround_sheet", got)
	}
	if got := characterCoverResourceID(projectapp.CharacterCardSummary{}); got != "" {
		t.Fatalf("empty card cover = %q, want empty", got)
	}
}
