package canvas

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// 本文件锁定写核的冲突策略与字段门行为（characterization / regression）：
// 断言改为从 capability 声明驱动，行为口径与 P1 声明化之前逐项等价。

func TestConflictPolicyFieldGateWritableAndElementPrefix(t *testing.T) {
	// canvasWritableFieldPath 直接消费 capability.Fields：Writable 字段的 Path 放行；
	// collection 父字段的 Element 声明子路径（含递归前缀）同样视为合法写入路径。
	fields := capability.Fields{
		"title":  {Path: "metadata.title", Kind: capability.KindString, Writable: true},
		"locked": {Path: "metadata.locked", Kind: capability.KindBoolean}, // 非 writable
		"bindings": {
			Path: "metadata.inputBindings", Kind: capability.KindCollection, Writable: true,
			Element: capability.Fields{
				"role": {Path: "role", Kind: capability.KindString},
				"nested": {
					Path: "nested", Kind: capability.KindCollection,
					Element: capability.Fields{"leaf": {Path: "leaf", Kind: capability.KindString}},
				},
			},
		},
	}
	for name, tc := range map[string]struct {
		path  string
		allow bool
	}{
		"writable path":          {"metadata.title", true},
		"writable collection":    {"metadata.inputBindings", true},
		"element child":          {"metadata.inputBindings.role", true},
		"recursive element leaf": {"metadata.inputBindings.nested.leaf", true},
		"non writable path":      {"metadata.locked", false},
		"unknown path":           {"metadata.fieldGateUnknown", false},
		"unknown element child":  {"metadata.inputBindings.fieldGateUnknown", false},
		"element path overrun":   {"metadata.inputBindings.role.extra", false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := canvasWritableFieldPath(fields, tc.path); got != tc.allow {
				t.Fatalf("canvasWritableFieldPath(%q) = %v, want %v", tc.path, got, tc.allow)
			}
		})
	}

	// 端到端：builtin registry 的固定 descriptor 上验证字段门裁决口径。
	withStrictFieldGate(t)
	for name, tc := range map[string]struct {
		nodeType string
		path     string
		allow    bool
	}{
		"text writable title":    {"text", "title", true},
		"text writable composer": {"text", "metadata.composerContent", true},
		"chart element role":     {"chart", "metadata.inputBindings.role", true},
		"readonly locked":        {"text", "metadata.locked", false},
		"readonly asset id":      {"shortplay-asset", "metadata.shortplayAssetId", false},
		"unknown field":          {"text", "metadata.fieldGateUnknown", false},
	} {
		t.Run(name, func(t *testing.T) {
			err := canvasFieldGateAllowsPath(fieldGateNode(tc.nodeType), tc.path)
			if tc.allow && err != nil {
				t.Fatalf("path %q should be allowed: %v", tc.path, err)
			}
			if !tc.allow && !errors.Is(err, ErrCanvasOperationConflict) {
				t.Fatalf("path %q should be rejected as operation conflict: %v", tc.path, err)
			}
		})
	}

	// id / updatedAt 簿记 / task 结果路径仍按当前系统例外放行，不经 Fields 白名单。
	node := map[string]any{
		"id": "node", "type": "text", "updatedAt": "server-1",
		"metadata": map[string]any{
			"taskId": "task-1", "taskUpdatedAt": "2026-04-01T00:00:02Z",
			"taskStatus": "running", "status": "running", "content": "old",
			"storageKey": "old", "assetId": "old", "richText": map[string]any{}, "progress": float64(10),
		},
	}
	for _, path := range []string{
		"id", "updatedAt",
		"metadata.taskId", "metadata.taskUpdatedAt", "metadata.taskStatus",
		"metadata.status", "metadata.content", "metadata.storageKey",
		"metadata.assetId", "metadata.richText", "metadata.progress",
	} {
		if err := canvasFieldGateAllowsPath(node, path); err != nil {
			t.Errorf("system path %q rejected: %v", path, err)
		}
	}
}

func TestConflictPolicySetFieldWhitelistCurrentBehavior(t *testing.T) {
	// 顶层 set_field 白名单来自 capability.DocumentFields 声明，顺序保持原 emission 序。
	for _, field := range capability.DocumentFields().Ordered() {
		if !allowedCanvasOperationField(field) {
			t.Errorf("field %q declared in capability.DocumentFields but rejected", field)
		}
	}
	if got := capability.DocumentFields().Ordered(); len(got) != 12 || got[0] != "title" || got[len(got)-1] != "edgePresentation" {
		t.Fatalf("document field order drifted: %v", got)
	}
	for _, field := range []string{"title", "idCounters", "edgePresentation"} {
		if !allowedCanvasOperationField(field) {
			t.Errorf("field %q should be allowed by current whitelist", field)
		}
	}
	for _, field := range []string{"metadata.title", "nodes", "connections", "fieldGateUnknown"} {
		if allowedCanvasOperationField(field) {
			t.Errorf("field %q should be rejected by current whitelist", field)
		}
	}
	for field, spec := range capability.DocumentFields() {
		if spec.Optional && !allowedCanvasOperationField(field) {
			t.Errorf("optional field %q is not in the operation whitelist", field)
		}
	}
	if counters, ok := capability.DocumentField("idCounters"); !ok || counters.MergePolicy != capability.MergePolicyHighWater {
		t.Fatalf("idCounters high-water declaration missing: %#v, %v", counters, ok)
	}

	basePayload := func() map[string]json.RawMessage {
		return map[string]json.RawMessage{
			"nodes":            json.RawMessage(`[]`),
			"connections":      json.RawMessage(`[]`),
			"title":            json.RawMessage(`"t"`),
			"edgePresentation": json.RawMessage(`{"mode":"curve"}`),
		}
	}

	t.Run("title current behavior", func(t *testing.T) {
		payload := basePayload()
		err := applyCanvasOperations(payload, []CanvasOperation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"t2"`), BeforeValue: json.RawMessage(`"t"`)}})
		if err != nil || string(payload["title"]) != `"t2"` {
			t.Fatalf("title set_field = %s, %v; want t2", payload["title"], err)
		}
	})

	t.Run("edgePresentation current behavior", func(t *testing.T) {
		payload := basePayload()
		err := applyCanvasOperations(payload, []CanvasOperation{{Type: "set_field", Field: "edgePresentation", Value: json.RawMessage(`{"mode":"orthogonal"}`), BeforeValue: json.RawMessage(`{"mode":"curve"}`)}})
		if err != nil || string(payload["edgePresentation"]) != `{"mode":"orthogonal"}` {
			t.Fatalf("edgePresentation set_field = %s, %v", payload["edgePresentation"], err)
		}
	})

	t.Run("idCounters current behavior", func(t *testing.T) {
		payload := map[string]json.RawMessage{
			"nodes": json.RawMessage(`[]`), "connections": json.RawMessage(`[]`),
			"idCounters": json.RawMessage(`{"node":5}`),
		}
		err := applyCanvasOperations(payload, []CanvasOperation{{Type: "set_field", Field: "idCounters", Value: json.RawMessage(`{"node":6}`), BeforeValue: json.RawMessage(`{"node":4}`)}})
		if err != nil || !strings.Contains(string(payload["idCounters"]), `"node":6`) {
			t.Fatalf("idCounters set_field = %s, %v; want node=6", payload["idCounters"], err)
		}
	})

	t.Run("unknown field rejected", func(t *testing.T) {
		err := applyCanvasOperations(basePayload(), []CanvasOperation{{Type: "set_field", Field: "fieldGateUnknown", Value: json.RawMessage(`1`), BeforeValue: json.RawMessage(`null`)}})
		if err == nil || !strings.Contains(err.Error(), "不支持的画布字段操作") {
			t.Fatalf("unknown set_field error = %v, want unsupported field", err)
		}
	})

	t.Run("optional omitted value becomes null", func(t *testing.T) {
		payload := basePayload()
		err := applyCanvasOperations(payload, []CanvasOperation{{Type: "set_field", Field: "edgePresentation", BeforeValue: json.RawMessage(`{"mode":"curve"}`)}})
		if err != nil {
			t.Fatalf("omitted optional value rejected: %v", err)
		}
		if _, exists := payload["edgePresentation"]; exists {
			t.Fatalf("omitted optional value should delete field, got %s", payload["edgePresentation"])
		}
	})

	t.Run("required omitted value rejected", func(t *testing.T) {
		err := applyCanvasOperations(basePayload(), []CanvasOperation{{Type: "set_field", Field: "title", BeforeValue: json.RawMessage(`"t"`)}})
		if err == nil || !strings.Contains(err.Error(), "缺少 value") {
			t.Fatalf("omitted required value error = %v, want missing value", err)
		}
	})
}

func TestConflictPolicyTaskTimestampHelpers(t *testing.T) {
	t.Run("hasTaskIdentityFence", func(t *testing.T) {
		node := map[string]any{"metadata": map[string]any{"taskId": "task-1"}}
		matching := map[string]json.RawMessage{"metadata.taskId": json.RawMessage(`"task-1"`)}
		if !hasTaskIdentityFence(node, matching) {
			t.Fatal("matching taskId before should establish the fence")
		}
		for name, before := range map[string]map[string]json.RawMessage{
			"mismatched taskId": {"metadata.taskId": json.RawMessage(`"task-2"`)},
			"empty taskId":      {"metadata.taskId": json.RawMessage(`""`)},
			"null taskId":       {"metadata.taskId": json.RawMessage(`null`)},
			"non-string taskId": {"metadata.taskId": json.RawMessage(`1`)},
			"missing taskId":    {},
		} {
			t.Run(name, func(t *testing.T) {
				if hasTaskIdentityFence(node, before) {
					t.Fatalf("%s should not establish the fence", name)
				}
			})
		}
		withoutTaskID := map[string]any{"metadata": map[string]any{}}
		if hasTaskIdentityFence(withoutTaskID, matching) {
			t.Fatal("node without taskId should not establish the fence")
		}
	})

	t.Run("taskTimestampPatchIsMergeable", func(t *testing.T) {
		before := map[string]json.RawMessage{"metadata.taskId": json.RawMessage(`"task-1"`)}
		base := func() map[string]json.RawMessage {
			return map[string]json.RawMessage{"metadata.taskUpdatedAt": json.RawMessage(`"2026-04-01T00:00:03Z"`)}
		}
		if !taskTimestampPatchIsMergeable(base(), before) {
			t.Fatal("valid timestamp patch with taskId baseline should be mergeable")
		}
		nullPatch := base()
		nullPatch["metadata.taskUpdatedAt"] = json.RawMessage(`null`)
		emptyPatch := base()
		emptyPatch["metadata.taskUpdatedAt"] = json.RawMessage(`""`)
		rebindPatch := base()
		rebindPatch["metadata.taskId"] = json.RawMessage(`"task-1"`)
		wholeMetadataPatch := base()
		wholeMetadataPatch["metadata"] = json.RawMessage(`{"taskId":"task-1"}`)
		for name, tc := range map[string]struct {
			patch  map[string]json.RawMessage
			before map[string]json.RawMessage
		}{
			"null timestamp":        {nullPatch, before},
			"empty timestamp":       {emptyPatch, before},
			"missing timestamp":     {map[string]json.RawMessage{}, before},
			"taskId in patch":       {rebindPatch, before},
			"whole metadata patch":  {wholeMetadataPatch, before},
			"missing taskId before": {base(), map[string]json.RawMessage{}},
		} {
			t.Run(name, func(t *testing.T) {
				if taskTimestampPatchIsMergeable(tc.patch, tc.before) {
					t.Fatalf("%s should not be mergeable", name)
				}
			})
		}
	})

	t.Run("mergeTimestampMonotonically", func(t *testing.T) {
		node := func() map[string]any {
			return map[string]any{"metadata": map[string]any{"taskUpdatedAt": "2026-04-01T00:00:02Z"}}
		}
		current := func(n map[string]any) string {
			value, _ := canvasPathValue(n, "metadata.taskUpdatedAt")
			text, _ := value.(string)
			return text
		}
		// 较新（含 RFC3339Nano 小数秒）写入，且不回退。
		fresh := node()
		if err := mergeTimestampMonotonically(fresh, capability.TaskRules().TimestampPath, json.RawMessage(`"2026-04-01T00:00:03.000000001Z"`)); err != nil {
			t.Fatalf("newer timestamp rejected: %v", err)
		}
		if got := current(fresh); got != "2026-04-01T00:00:03.000000001Z" {
			t.Fatalf("newer timestamp not applied: %q", got)
		}
		// 旧值不回退；同值幂等。
		if err := mergeTimestampMonotonically(fresh, capability.TaskRules().TimestampPath, json.RawMessage(`"2026-04-01T00:00:01Z"`)); err != nil {
			t.Fatalf("older timestamp rejected: %v", err)
		}
		if err := mergeTimestampMonotonically(fresh, capability.TaskRules().TimestampPath, json.RawMessage(`"2026-04-01T00:00:03.000000001Z"`)); err != nil {
			t.Fatalf("equal timestamp rejected: %v", err)
		}
		if got := current(fresh); got != "2026-04-01T00:00:03.000000001Z" {
			t.Fatalf("timestamp regressed or changed on idempotent merge: %q", got)
		}
		// 空串 / RFC3339Nano 解析失败 / 非字符串都拒绝。
		for name, raw := range map[string]json.RawMessage{
			"empty":       json.RawMessage(`""`),
			"whitespace":  json.RawMessage(`"   "`),
			"bad rfc3339": json.RawMessage(`"not-a-time"`),
			"number":      json.RawMessage(`1`),
			"null":        json.RawMessage(`null`),
		} {
			t.Run(name, func(t *testing.T) {
				if err := mergeTimestampMonotonically(node(), capability.TaskRules().TimestampPath, raw); err == nil {
					t.Fatalf("%s timestamp should be rejected", name)
				}
			})
		}
		// 当前值不是合法 RFC3339Nano 时同样拒绝。
		corrupt := map[string]any{"metadata": map[string]any{"taskUpdatedAt": "not-a-time"}}
		if err := mergeTimestampMonotonically(corrupt, capability.TaskRules().TimestampPath, json.RawMessage(`"2026-04-01T00:00:03Z"`)); err == nil {
			t.Fatal("corrupt current timestamp should be rejected")
		}
	})

	t.Run("parseTimestampValue", func(t *testing.T) {
		if ts, err := parseTimestampValue(json.RawMessage(`"2026-04-01T00:00:03.123456789Z"`)); err != nil || ts.IsZero() {
			t.Fatalf("RFC3339Nano parse = %v, %v", ts, err)
		}
		for name, raw := range map[string]json.RawMessage{
			"empty":      json.RawMessage(`""`),
			"bad format": json.RawMessage(`"2026/04/01"`),
			"number":     json.RawMessage(`1`),
		} {
			t.Run(name, func(t *testing.T) {
				if _, err := parseTimestampValue(raw); err == nil {
					t.Fatalf("%s timestamp should fail to parse", name)
				}
			})
		}
	})

	t.Run("isTaskResultPath", func(t *testing.T) {
		rules := capability.TaskRules()
		if timestamp := capability.TaskTimestampField(); timestamp.MergePolicy != capability.MergePolicyLWWTimestamp || timestamp.Path != rules.TimestampPath {
			t.Fatalf("task timestamp declaration drifted: %#v", timestamp)
		}
		if result := capability.TaskResultField(); result.MergePolicy != capability.MergePolicyTaskFence || result.FencePath != rules.FencePath || result.TimestampPath != rules.TimestampPath {
			t.Fatalf("task result declaration drifted: %#v", result)
		}
		paths := []string{rules.TimestampPath, rules.FencePath, rules.MetadataPrefix + rules.Prefix + "Status"}
		for _, key := range rules.ResultKeys {
			paths = append(paths, rules.MetadataPrefix+key)
		}
		for _, path := range paths {
			if !isTaskResultPath(path) {
				t.Errorf("path %q should be a task result path", path)
			}
		}
		for _, path := range []string{
			"metadata.prompt", "metadata.locked", "metadata.inputBindings.role", "title", rules.KeyOf(rules.TimestampPath),
		} {
			if isTaskResultPath(path) {
				t.Errorf("path %q should not be a task result path", path)
			}
		}
	})
}

func TestConflictPolicyIDCountersHighWater(t *testing.T) {
	merged, err := mergeHighWaterCounters("idCounters",
		json.RawMessage(`{"node":5,"edge":2}`), // current
		json.RawMessage(`{"node":4,"shot":1}`), // stale before
		json.RawMessage(`{"node":7,"edge":1}`), // value
	)
	if err != nil {
		t.Fatal(err)
	}
	if merged["node"] != 7 || merged["edge"] != 2 || merged["shot"] != 1 {
		t.Fatalf("per-prefix max = %v, want node=7 edge=2 shot=1", merged)
	}

	// 更旧的 before/value 不会让高水位回退。
	noRollback, err := mergeHighWaterCounters("idCounters",
		json.RawMessage(`{"node":9}`), json.RawMessage(`{"node":8}`), json.RawMessage(`{"node":3}`),
	)
	if err != nil || noRollback["node"] != 9 {
		t.Fatalf("stale merge = %v, %v; want node=9", noRollback, err)
	}

	// null / 空对象 / 缺省快照不贡献计数。
	empty, err := mergeHighWaterCounters("idCounters", json.RawMessage(`null`), json.RawMessage(`{}`), json.RawMessage(`{"node":6}`))
	if err != nil || len(empty) != 1 || empty["node"] != 6 {
		t.Fatalf("empty merge = %v, %v; want only node=6", empty, err)
	}

	// 畸形输入整笔拒绝，而不是静默丢掉计数器。
	for name, raw := range map[string]json.RawMessage{
		"non number":   json.RawMessage(`{"node":"x"}`),
		"nested":       json.RawMessage(`{"node":{"n":1}}`),
		"array":        json.RawMessage(`[1,2]`),
		"fraction":     json.RawMessage(`{"node":1.5}`),
		"invalid json": json.RawMessage(`{bad`),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := mergeHighWaterCounters("idCounters", json.RawMessage(`{"node":5}`), raw); err == nil {
				t.Fatalf("malformed %s accepted", name)
			}
		})
	}

	// idCounters 合并不会顺带覆盖 title 等其他字段。
	payload := map[string]json.RawMessage{
		"title":      json.RawMessage(`"keep"`),
		"idCounters": json.RawMessage(`{"node":5}`),
	}
	countersSpec, ok := capability.DocumentField("idCounters")
	if !ok {
		t.Fatal("idCounters declaration missing")
	}
	if err := applyCanvasSetField(payload, countersSpec, json.RawMessage(`{"node":6}`), json.RawMessage(`{"node":4}`), rawJSON(payload["idCounters"]), true); err != nil {
		t.Fatal(err)
	}
	if string(payload["title"]) != `"keep"` {
		t.Fatalf("title changed by idCounters merge: %s", payload["title"])
	}
	if !strings.Contains(string(payload["idCounters"]), `"node":6`) {
		t.Fatalf("idCounters not raised: %s", payload["idCounters"])
	}
}

func TestConflictPolicyExactCasDefault(t *testing.T) {
	svc := newCanvasOperationTestService(t)
	project := &model.CanvasProject{ID: "canvas", UserID: "user", Title: "old"}
	seedCanvasServiceTestDoc(t, svc.repo, project, `{"nodes":[],"connections":[],"title":"old"}`)
	baseRevision := project.Revision

	first := CanvasOperationsRequest{
		MutationID: "exact-cas-first", BaseRevision: &baseRevision,
		Operations: []CanvasOperation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"new"`), BeforeValue: json.RawMessage(`"old"`)}},
	}
	firstResult, err := svc.ApplyUserCanvasOperations("user", "canvas", first)
	if err != nil {
		t.Fatal(err)
	}

	// 同一 mutationId + 同一 payload 重放幂等：不新增 revision。
	replay, err := svc.ApplyUserCanvasOperations("user", "canvas", first)
	if err != nil || replay.Revision != firstResult.Revision {
		t.Fatalf("replay = %#v, %v; want revision %d", replay, err, firstResult.Revision)
	}

	// 相同基线 revision、不同（过期的）before 按 exact-cas 默认策略冲突：409 operation conflict。
	stale := CanvasOperationsRequest{
		MutationID: "exact-cas-stale", BaseRevision: &baseRevision,
		Operations: []CanvasOperation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"other"`), BeforeValue: json.RawMessage(`"old"`)}},
	}
	_, err = svc.ApplyUserCanvasOperations("user", "canvas", stale)
	var appError *kernel.AppError
	if !errors.As(err, &appError) || appError.Status != http.StatusConflict || appError.Reason != "canvas_field_conflict" {
		t.Fatalf("stale before error = %#v, want 409 canvas_field_conflict", err)
	}

	// 目标值与当前值相同的新请求按当前值匹配幂等收敛（before 过期也不覆盖）。
	converged := CanvasOperationsRequest{
		MutationID: "exact-cas-same-value", BaseRevision: &baseRevision,
		Operations: []CanvasOperation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"new"`), BeforeValue: json.RawMessage(`"old"`)}},
	}
	if _, err := svc.ApplyUserCanvasOperations("user", "canvas", converged); err != nil {
		t.Fatalf("same-value converge rejected: %v", err)
	}
	stored, err := svc.repo.CanvasProjectForUser("user", "canvas")
	if err != nil || stored.Title != "new" {
		t.Fatalf("stored title = %q, %v; want new", stored.Title, err)
	}
}
