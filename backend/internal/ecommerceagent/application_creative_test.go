package ecommerceagent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCreativeJSONPreservesLargeIntegers(t *testing.T) {
	var values map[string]any
	raw := json.RawMessage(`{"config":{"seed":9007199254740993},"metadata":{"request":18446744073709551615},"samples":[-9007199254740993,3]}`)
	if err := decodeCreativeJSON(raw, &values); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	for _, number := range []string{"9007199254740993", "18446744073709551615", "-9007199254740993"} {
		if !strings.Contains(string(encoded), number) {
			t.Fatalf("lost integer %s: %s", number, encoded)
		}
	}
	if err := decodeCreativeJSON(json.RawMessage(`{} {}`), &values); err == nil {
		t.Fatal("accepted trailing JSON")
	}
}

type creativeTypedNilStore struct{ CreativeStore }

func TestCreativeTypedNilStoreFailsClosed(t *testing.T) {
	var store *creativeTypedNilStore
	if _, err := NewCreativeApplication(store, CreativeDeps{}); err == nil {
		t.Fatal("accepted typed nil store")
	}
	runtime := &CreativeApplication{repo: store}
	if err := runtime.Ready(); err == nil {
		t.Fatal("manual typed nil accepted")
	}
	var absent *CreativeApplication
	if _, _, err := absent.PrepareWorkbenchTask("owner", json.RawMessage(`{}`), "prompt"); err == nil {
		t.Fatal("nil application accepted task")
	}
	if _, err := absent.ValidateWorkbenchResult("owner", WorkbenchInput{}, json.RawMessage(`{}`)); err == nil {
		t.Fatal("nil application accepted result")
	}
}
