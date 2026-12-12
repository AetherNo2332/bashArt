package application

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
)

type constructorStore struct{ Store }
type constructorHost struct {
	Host
	lock sync.Locker
}

func (h constructorHost) CharacterTaskLocker() sync.Locker { return h.lock }

func TestRuntimeRejectsMissingAuthorities(t *testing.T) {
	var typedNil *constructorStore
	for _, store := range []Store{nil, typedNil} {
		if _, err := NewRuntime(store, constructorHost{lock: &sync.Mutex{}}); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("missing store error = %v", err)
		}
	}
	var nilHost *constructorHost
	if _, err := NewRuntime(constructorStore{}, nilHost); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("typed nil host: %v", err)
	}
	var nilLocker *sync.Mutex
	if _, err := NewRuntime(constructorStore{}, constructorHost{lock: nilLocker}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("typed nil lock: %v", err)
	}
}

func TestCharacterDefinitionKeepsLargeNumbersAndRejectsTrailingJSON(t *testing.T) {
	raw := json.RawMessage(`{"count":9007199254740993,"nested":{"cost":1.0000000000000001}}`)
	normalized, err := normalizedCharacterDefinition(raw)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := projectmod.CharacterAssetPayload("asset", "version", "角色", normalized, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Data struct {
			Definition json.RawMessage `json:"definition"`
		} `json:"data"`
	}
	if err := decodeJSON([]byte(payload), &document); err != nil {
		t.Fatal(err)
	}
	var value map[string]json.Number
	var definition map[string]json.RawMessage
	if err := decodeJSON(document.Data.Definition, &definition); err != nil {
		t.Fatal(err)
	}
	if string(definition["count"]) != "9007199254740993" {
		t.Fatalf("rounded count: %s", definition["count"])
	}
	if err := decodeJSON(definition["nested"], &value); err != nil {
		t.Fatal(err)
	}
	if value["cost"].String() != "1.0000000000000001" {
		t.Fatalf("rounded cost: %s", value["cost"])
	}
	if _, err := normalizedCharacterDefinition(append(raw, []byte(` {}`)...)); err == nil {
		t.Fatal("accepted trailing JSON")
	}
	if _, err := normalizedCharacterDefinition(json.RawMessage(`[]`)); err == nil {
		t.Fatal("accepted array definition")
	}
}

func TestImageFinalizerRejectsInvalidJSONWithoutCallingHost(t *testing.T) {
	runtime := &Runtime{}
	task := model.Task{InputJSON: `{"metadata":{"operation":"project_asset_image"}}`}
	if _, err := runtime.FinalizeProjectAssetImageTask(task, json.RawMessage(`{"images":[]} {}`)); err == nil {
		t.Fatal("accepted trailing JSON")
	}
	if _, err := runtime.FinalizeProjectAssetImageTask(task, json.RawMessage(`null`)); err == nil {
		t.Fatal("accepted null binding result")
	}
}
