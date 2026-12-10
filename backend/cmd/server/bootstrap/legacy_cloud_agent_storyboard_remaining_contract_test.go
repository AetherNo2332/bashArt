package bootstrap

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStoryboardRemainingSchemaContracts(t *testing.T) {
	cases := []struct {
		name  string
		args  map[string]any
		valid bool
	}{
		{"add assets", map[string]any{"action": "add_assets", "rowId": "r", "assets": []any{map[string]any{"ref": "hero", "role": "character"}}}, true},
		{"empty delta", map[string]any{"action": "add_assets", "rowId": "r", "assets": []any{}}, false},
		{"upsert", map[string]any{"action": "upsert_assets", "rowIds": []string{"r"}, "assets": []any{map[string]any{"ref": "hero", "role": "character"}}}, true},
		{"empty shared delta", map[string]any{"action": "remove_references", "references": []string{}}, false},
		{"shared delta", map[string]any{"action": "add_references", "references": []string{"hero"}}, true},
		{"stable operation", map[string]any{"action": "update", "operationId": "task/chunk-1", "rowId": "r", "patch": map[string]any{"dialogue": "new"}}, true},
		{"scoped scalar", map[string]any{"action": "update", "rowId": "r", "storyboardRevision": "revision", "patch": map[string]any{"dialogue": "new"}}, true},
		{"scoped asset patch", map[string]any{"action": "update", "rowId": "r", "storyboardRevision": "revision", "patch": map[string]any{"assets": []any{}}}, false},
		{"scoped batch assets", map[string]any{"action": "update", "storyboardRevision": "revision", "updates": []any{map[string]any{"rowId": "r", "patch": map[string]any{"assets": []any{}}}}}, false},
		{"scoped append", map[string]any{"action": "append_rows", "storyboardRevision": "revision", "rows": []any{map[string]any{"durationSeconds": 5.0, "plotDescription": "new"}}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.args["nodeId"] = "board"
			raw, _ := json.Marshal(tc.args)
			err := validateCloudAgentToolArguments(workflowTool(t, "storyboard"), string(raw))
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
		})
	}
}

func TestStoryboardEmptyOperationQueryRejected(t *testing.T) {
	s, canvas := storyboardFieldReadFixture(t, []map[string]any{{"id": "r", "durationSeconds": 5.0, "plotDescription": "row"}})
	if _, err := storyboardAdapter().ReadStoryboard(s.repo, "user", canvas.ID, cloudAgentStoryboardCall(t, "storyboard", "empty-ops", map[string]any{"nodeId": "board", "operationIds": []string{}})); err == nil {
		t.Fatal("explicit empty query silently accepted")
	}
}

func TestStoryboardOperationQueryValidationBeforeRepository(t *testing.T) {
	for name, ids := range map[string][]string{"short": {"short"}, "duplicate": {"task/chunk-1", "task/chunk-1"}, "unicode-short": {"批次一"}} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("invalid query touched repository: %v", recovered)
				}
			}()
			_, err := storyboardAdapter().ReadStoryboard(nil, "user", "canvas", cloudAgentStoryboardCall(t, "storyboard", "invalid-operations", map[string]any{"nodeId": "board", "operationIds": ids}))
			if err == nil {
				t.Fatal("invalid operation query accepted")
			}
		})
	}
}

func TestStoryboardScopedConflictFeedbackRefreshesBothVersions(t *testing.T) {
	req := tierAutoRequest()
	state := cloudAgentRuntime{Request: req, Canonical: canonicalAgentRequest{Tools: cloudAgentTools(req)}}
	call := cloudAgentStoryboardCall(t, "storyboard", "conflict", map[string]any{"snapshotHash": "old", "storyboardRevision": "old-revision", "operationId": "fill/chunk-1", "nodeId": "board", "action": "update", "rowId": "row", "patch": map[string]any{"dialogue": "keep"}})
	detail := map[string]any{}
	cloudAgentSnapshotFeedback(&state, call, detail)
	visible := cloudAgentReceiptForAgentWithState(&state, "storyboard", detail, creationConflict("内容已变化")).(map[string]any)
	raw, _ := json.Marshal(visible)
	if visible["requiredAction"] != "reread" || visible["retryArgumentsPatch"] != nil || strings.Contains(string(raw), "snapshot") {
		t.Fatalf("冲突泄漏服务端令牌: %s", raw)
	}
	next, ok := visible["nextRead"].(map[string]any)
	if !ok || next["tool"] != "storyboard" {
		t.Fatalf("缺少定向重读: %v", visible)
	}
}
