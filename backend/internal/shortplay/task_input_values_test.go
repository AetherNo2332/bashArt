package shortplay

import (
	"encoding/json"
	"testing"
)

func TestTaskInputValuesPreservesLargeIntegerAndNull(t *testing.T) {
	raw := json.RawMessage(`{"metadata":{"assetId":7},"textOptions":{"maxOutputTokens":8192},"referenceImages":[{"bytes":9007199254740993,"width":0,"height":-1},null,{"bytes":null}]}`)
	values, err := DecodeTaskInputValues(raw)
	if err != nil {
		t.Fatal(err)
	}
	if values.AssetID == nil || *values.AssetID != 7 || values.MaxOutputTokens == nil || *values.MaxOutputTokens != 8192 {
		t.Fatalf("values = %+v", values)
	}
	if len(values.References) != 3 {
		t.Fatalf("references = %+v", values.References)
	}
	ref := values.References[0]
	if ref.Bytes == nil || *ref.Bytes != int64(9007199254740993) || ref.Width == nil || *ref.Width != 0 || ref.Height == nil || *ref.Height != -1 {
		t.Fatalf("reference = %+v", ref)
	}
	if values.References[1].Bytes != nil || values.References[2].Bytes != nil {
		t.Fatalf("null became a value: %+v", values.References)
	}
	for _, empty := range []string{`{}`, `null`, `{"metadata":null,"textOptions":null,"referenceImages":null}`} {
		values, err := DecodeTaskInputValues(json.RawMessage(empty))
		if err != nil || values.AssetID != nil || values.MaxOutputTokens != nil || len(values.References) != 0 {
			t.Fatalf("empty %s = %+v, %v", empty, values, err)
		}
	}
}

func TestTaskInputValuesRejectsFractionAndOverflow(t *testing.T) {
	for _, raw := range []string{
		`{"metadata":{"assetId":1.5}}`,
		`{"textOptions":{"maxOutputTokens":"8192"}}`,
		`{"referenceImages":[{"bytes":9223372036854775808}]}`,
		`{"referenceImages":[{"width":1.25}]}`,
		`{`,
	} {
		if _, err := DecodeTaskInputValues(json.RawMessage(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
