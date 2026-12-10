package receipt

import (
	"reflect"
	"testing"
)

func TestTokenRulesPreserveContainersAndTopLevelFacts(t *testing.T) {
	fields := map[string]any{
		"Snapshot_Hash": " hash ", "snapshot": "unrecorded",
		"sceneHash": "<placeholder>", "mediaSnapshotHash": "mediaSnapshotHash",
		"nested": []map[string]any{{"snapshotHash": "nested", "ok": 1}},
		"parts":  []any{"stale_snapshot  版本令牌 text", nil},
	}
	if got := TopLevelTokens(fields); !reflect.DeepEqual(got, map[string]string{"snapshothash": " hash "}) {
		t.Fatalf("top-level token rules changed: %#v", got)
	}
	clean := ScrubModelValue(fields)
	if _, exists := clean["Snapshot_Hash"]; exists {
		t.Fatal("token remained visible")
	}
	if clean["nested"].([]map[string]any)[0]["ok"] != 1 || clean["parts"].([]any)[0] != "text" {
		t.Fatalf("container or text semantics changed: %#v", clean)
	}
	if fields["nested"].([]map[string]any)[0]["snapshotHash"] != "nested" {
		t.Fatal("scrubbing mutated the source")
	}
	if ScrubModelValue[any](nil) != nil {
		t.Fatal("nil changed")
	}
}

func TestStaleRewriteKeepsExhaustedRetryPolicy(t *testing.T) {
	textValue := func(text string) any { return text }
	fields := map[string]any{"field": "snapshotHash", "issue": "stale_snapshot", "requiredAction": "ask_user", "message": "ask"}
	clean := RewriteModelStale(fields, "stale_snapshot", "read target", textValue)
	if clean["requiredAction"] != "ask_user" || clean["message"] != "ask" {
		t.Fatalf("exhausted retry policy changed: %#v", clean)
	}
	delete(fields, "requiredAction")
	clean = RewriteModelStale(fields, "reread_required", "read target", textValue)
	if clean["requiredAction"] != "reread" || clean["message"] != "read target" {
		t.Fatalf("reread policy changed: %#v", clean)
	}
	if _, exists := clean["field"]; exists {
		t.Fatal("internal repair field remained visible")
	}
}
