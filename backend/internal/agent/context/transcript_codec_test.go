package context

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRestoreMessagesRejectsSequenceAndPreparationCorruption(t *testing.T) {
	cases := []struct {
		name        string
		records     []TranscriptRecord
		preparation *FrozenPreparation
		want        string
	}{
		{"canonical gap", []TranscriptRecord{{Kind: "canonical", Sequence: 2, MessageJSON: `{"role":"user"}`}}, nil, "message sequence"},
		{"history gap", []TranscriptRecord{{Kind: "history", Sequence: 2, MessageJSON: `{"role":"user"}`}}, nil, "history sequence"},
		{"invalid pi JSON", []TranscriptRecord{{Kind: "pi", Sequence: 1, MessageJSON: `{`}}, nil, "Pi Agent message sequence"},
		{"unknown kind", []TranscriptRecord{{Kind: "unknown", Sequence: 1, MessageJSON: `{}`}}, nil, "kind is unsupported"},
		{"missing preparation host", []TranscriptRecord{{Kind: "pi_compaction", Sequence: 1, MessageJSON: `{}`}}, nil, "preparation is invalid"},
		{"digest mismatch", []TranscriptRecord{{Kind: "pi_compaction", Sequence: 1, MessageJSON: `{}`}}, &FrozenPreparation{PreparationDigest: "wrong"}, "preparation is invalid"},
		{"duplicate preparation", []TranscriptRecord{{Kind: "pi_compaction", Sequence: 1, MessageJSON: `{}`}}, &FrozenPreparation{Preparation: json.RawMessage(`{}`), PreparationDigest: transcriptDigest(`{}`)}, "preparation is invalid"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := RestoreMessages(test.records, test.preparation)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestRestoreMessagesKeepsIndependentKindSequencesAndFrozenBytes(t *testing.T) {
	raw := `{ "boundary": 1 }`
	preparation := &FrozenPreparation{PreparationDigest: transcriptDigest(raw)}
	result, err := RestoreMessages([]TranscriptRecord{
		{Kind: "pi", Sequence: 1, MessageJSON: `{}`},
		{Kind: "pi_compaction", Sequence: 1, MessageJSON: raw},
		{Kind: "canonical", Sequence: 1, MessageJSON: `{"role":"user","content":"原文"}`},
		{Kind: "history", Sequence: 1, MessageJSON: `{"role":"assistant","content":"回复"}`},
	}, preparation)
	if err != nil {
		t.Fatal(err)
	}
	if string(preparation.Preparation) != raw || len(result.Canonical) != 1 || len(result.History) != 1 {
		t.Fatalf("restored = %#v, preparation = %s", result, preparation.Preparation)
	}
}
