package write

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"bashart/backend/foundation/identity"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
)

// fakeModelCatalog 是 api.ModelCatalog 的窄 fake：记录调用、按模型返回能力或错误。
type fakeModelCatalog struct {
	mu    sync.Mutex
	caps  map[string]api.ModelCapability
	err   error
	calls []string
}

func (c *fakeModelCatalog) Capabilities(ctx context.Context, modelID string) (api.ModelCapability, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, modelID)
	if c.err != nil {
		return api.ModelCapability{}, c.err
	}
	mc, ok := c.caps[modelID]
	if !ok {
		return api.ModelCapability{}, api.ErrCapabilityUnavailable
	}
	return mc, nil
}

func (c *fakeModelCatalog) callCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.calls)
}

func enumOption(values []string, def string) api.ModelOptionCapability {
	return api.ModelOptionCapability{Values: values, Default: def}
}

func modelCapability(modelID string, options map[string]api.ModelOptionCapability) api.ModelCapability {
	return api.ModelCapability{ModelID: modelID, Options: options}
}

func newCatalogFixture(t *testing.T, catalog api.ModelCatalog) *fixture {
	t.Helper()
	store := contracttest.NewMemoryStore()
	canvasID := "c_" + t.Name()
	store.SeedCanvas(canvasID, "owner-1", 0)
	a, err := New(Deps{Store: store, Authorizer: contracttest.AllowAll{},
		ChangeSink: &contracttest.RecordingSink{}, Catalog: catalog})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return &fixture{t: t, applier: a, store: store, sink: &contracttest.RecordingSink{},
		canvasID: canvasID, principal: identity.Principal{UserID: "owner-1"}}
}

func (f *fixture) switchModelCmd(nodeID, modelID string, extra ...api.FieldWrite) api.Command {
	f.seq++
	writes := []api.FieldWrite{{NodeID: nodeID, Path: "model", Value: json.RawMessage(`"` + modelID + `"`)}}
	writes = append(writes, extra...)
	return api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		FieldWrites:  writes,
	}
}

func jsonStringField(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("字段值不是 JSON 字符串: %s (%v)", raw, err)
	}
	return s
}

func noteFor(notes []api.SettingNote, field string) (api.SettingNote, bool) {
	for _, n := range notes {
		if n.Field == field {
			return n, true
		}
	}
	return api.SettingNote{}, false
}

func TestModelSwitch_KeepsSupportedValues(t *testing.T) {
	cases := []struct {
		name        string
		initial     map[string]json.RawMessage
		directSeeds map[string]json.RawMessage
		cap         api.ModelCapability
	}{
		{
			name: "新模型支持 ratio/size 时原样保留（字节不变、不重写、无 note）",
			initial: map[string]json.RawMessage{
				"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"16:9"`), "size": json.RawMessage(`"1024x1024"`), "sizeSource": json.RawMessage(`"manual"`),
			},
			cap: modelCapability("model-B", map[string]api.ModelOptionCapability{
				"ratio": enumOption([]string{"1:1", "16:9"}, "1:1"),
				"size":  enumOption([]string{"1024x1024"}, "1024x1024"),
			}),
		},
		{
			name: "sizeSource=reference 跳过尺寸键校验",
			initial: map[string]json.RawMessage{
				"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"4:3"`), "size": json.RawMessage(`"512x512"`), "sizeSource": json.RawMessage(`"reference"`),
			},
			cap: modelCapability("model-B", map[string]api.ModelOptionCapability{
				"ratio": enumOption([]string{"1:1"}, "1:1"),
				"size":  enumOption([]string{"1024x1024"}, "1024x1024"),
			}),
		},
		{
			name: "auto 哨兵值原样保留",
			initial: map[string]json.RawMessage{
				"model": json.RawMessage(`"model-A"`),
			},
			directSeeds: map[string]json.RawMessage{"ratio": json.RawMessage(`"auto"`)},
			cap: modelCapability("model-B", map[string]api.ModelOptionCapability{
				"ratio": enumOption([]string{"1:1"}, "1:1"),
			}),
		},
		{
			name: "能力 Values 为空表示不限",
			initial: map[string]json.RawMessage{
				"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"21:9"`),
			},
			cap: modelCapability("model-B", map[string]api.ModelOptionCapability{
				"ratio": {Default: "1:1"},
			}),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			catalog := &fakeModelCatalog{caps: map[string]api.ModelCapability{"model-B": tc.cap}}
			f := newCatalogFixture(t, catalog)
			nodeID := f.createNodeOf("image", tc.initial)
			for key, value := range tc.directSeeds {
				f.store.PutField(f.principal.UserID, f.canvasID, nodeID, "settings."+key, value, 1)
			}
			beforeRatio, _ := f.store.Field(f.principal.UserID, f.canvasID, nodeID, "settings.ratio")

			rec := f.apply(f.switchModelCmd(nodeID, "model-B"))

			if len(rec.Changes) != 1 || rec.Changes[0].NodeID != nodeID {
				t.Fatalf("changes = %+v", rec.Changes)
			}
			op := rec.Changes[0]
			if got := jsonStringField(t, op.Fields["model"]); got != "model-B" {
				t.Fatalf("model = %q, want model-B", got)
			}
			// 支持的设定值不重写、不进 change fields、不带 note；旧字段行版本保持不变。
			for _, kept := range []string{"ratio", "size", "quality", "resolution"} {
				if _, ok := op.Fields[kept]; ok {
					t.Fatalf("supported/kept field %s must not be rewritten: %+v", kept, op.Fields)
				}
			}
			if len(op.Notes) != 0 {
				t.Fatalf("notes = %+v, want none", op.Notes)
			}
			if len(tc.directSeeds) == 0 {
				afterRatio, ok := f.store.Field(f.principal.UserID, f.canvasID, nodeID, "settings.ratio")
				want, _ := tc.initial["ratio"]
				if !ok || string(afterRatio.Value) != string(want) || afterRatio.Version != beforeRatio.Version {
					t.Fatalf("ratio row changed: before=%+v after=%+v want=%s", beforeRatio, afterRatio, want)
				}
			}
			if got := catalog.callCount(); got != 1 {
				t.Fatalf("catalog 调用 %d 次，want 1", got)
			}
		})
	}
}

func TestModelSwitch_UnsupportedValueRejectedAndKeepsOldState(t *testing.T) {
	cases := []struct {
		name       string
		initial    map[string]json.RawMessage
		extraWrite []api.FieldWrite
		wantField  string
	}{
		{
			name: "旧 ratio 不被新模型支持：报错，模型与 ratio 都保持原样",
			initial: map[string]json.RawMessage{
				"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"4:3"`),
			},
			wantField: "ratio",
		},
		{
			name: "同命令显式给出的 ratio 不被新模型支持：同样报错",
			initial: map[string]json.RawMessage{
				"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"4:3"`),
			},
			extraWrite: []api.FieldWrite{{NodeID: "", Path: "ratio", Value: json.RawMessage(`"21:9"`)}},
			wantField:  "ratio",
		},
		{
			name: "旧 quality 不被新模型支持：报错",
			initial: map[string]json.RawMessage{
				"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"16:9"`), "quality": json.RawMessage(`"ultra"`),
			},
			wantField: "quality",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			catalog := &fakeModelCatalog{caps: map[string]api.ModelCapability{
				"model-B": modelCapability("model-B", map[string]api.ModelOptionCapability{
					"ratio":   enumOption([]string{"1:1", "16:9"}, "1:1"),
					"quality": enumOption([]string{"low", "high"}, "high"),
				}),
			}}
			f := newCatalogFixture(t, catalog)
			nodeID := f.createNodeOf("image", tc.initial)
			extra := append([]api.FieldWrite(nil), tc.extraWrite...)
			for i := range extra {
				extra[i].NodeID = nodeID
			}
			before := f.store.Revision(f.principal.UserID, f.canvasID)
			beforeModel, _ := f.store.Field(f.principal.UserID, f.canvasID, nodeID, "settings.model")
			beforeRatio, _ := f.store.Field(f.principal.UserID, f.canvasID, nodeID, "settings.ratio")

			err := f.applyErr(f.switchModelCmd(nodeID, "model-B", extra...))
			assertReason(t, err, api.ReasonUnsupportedValue)
			if !strings.Contains(err.Error(), tc.wantField+"=") {
				t.Fatalf("error should name offending field %q: %v", tc.wantField, err)
			}
			if f.store.Revision(f.principal.UserID, f.canvasID) != before {
				t.Fatal("unsupported value must reject the whole command without committing")
			}
			afterModel, _ := f.store.Field(f.principal.UserID, f.canvasID, nodeID, "settings.model")
			if string(afterModel.Value) != string(beforeModel.Value) || afterModel.Version != beforeModel.Version {
				t.Fatalf("model changed on rejected switch: before=%+v after=%+v", beforeModel, afterModel)
			}
			afterRatio, _ := f.store.Field(f.principal.UserID, f.canvasID, nodeID, "settings.ratio")
			if string(afterRatio.Value) != string(beforeRatio.Value) || afterRatio.Version != beforeRatio.Version {
				t.Fatalf("ratio changed on rejected switch: before=%+v after=%+v", beforeRatio, afterRatio)
			}
		})
	}
}

func TestModelSwitch_ExplicitSupportedValueWins(t *testing.T) {
	catalog := &fakeModelCatalog{caps: map[string]api.ModelCapability{
		"model-B": modelCapability("model-B", map[string]api.ModelOptionCapability{
			"ratio": enumOption([]string{"1:1", "16:9"}, "1:1"),
		}),
	}}
	f := newCatalogFixture(t, catalog)
	nodeID := f.createNodeOf("image", map[string]json.RawMessage{
		"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"4:3"`),
	})
	cmd := f.switchModelCmd(nodeID, "model-B", api.FieldWrite{NodeID: nodeID, Path: "ratio", Value: json.RawMessage(`"16:9"`)})
	rec := f.apply(cmd)
	if len(rec.Changes) != 1 {
		t.Fatalf("changes = %+v", rec.Changes)
	}
	op := rec.Changes[0]
	if got := jsonStringField(t, op.Fields["ratio"]); got != "16:9" {
		t.Fatalf("explicit ratio = %q, want 16:9", got)
	}
	if len(op.Notes) != 0 {
		t.Fatalf("notes = %+v, want none", op.Notes)
	}
	row, ok := f.store.Field(f.principal.UserID, f.canvasID, nodeID, "settings.ratio")
	if !ok || string(row.Value) != `"16:9"` || row.Version != rec.Revision {
		t.Fatalf("landed ratio = %+v (ok=%v)", row, ok)
	}
}

func TestModelSwitch_MultipleNodesResolvePerNodeCapability(t *testing.T) {
	catalog := &fakeModelCatalog{caps: map[string]api.ModelCapability{
		"model-B": modelCapability("model-B", map[string]api.ModelOptionCapability{
			"ratio": enumOption([]string{"1:1", "16:9"}, "1:1"),
		}),
		"model-C": modelCapability("model-C", map[string]api.ModelOptionCapability{
			"ratio": enumOption([]string{"4:3"}, "4:3"),
		}),
	}}
	f := newCatalogFixture(t, catalog)
	a := f.createNodeOf("image", map[string]json.RawMessage{
		"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"16:9"`),
	})
	b := f.createNodeOf("image", map[string]json.RawMessage{
		"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"4:3"`),
	})
	f.seq++
	cmd := api.Command{
		CanvasID: f.canvasID, Surface: api.SurfaceUser, OpID: f.opID(),
		BaseRevision: f.store.Revision(f.principal.UserID, f.canvasID),
		FieldWrites: []api.FieldWrite{
			{NodeID: a, Path: "model", Value: json.RawMessage(`"model-B"`)},
			{NodeID: b, Path: "model", Value: json.RawMessage(`"model-C"`)},
		},
	}
	f.apply(cmd)
	rowA, _ := f.store.Field(f.principal.UserID, f.canvasID, a, "settings.model")
	rowB, _ := f.store.Field(f.principal.UserID, f.canvasID, b, "settings.model")
	if string(rowA.Value) != `"model-B"` || string(rowB.Value) != `"model-C"` {
		t.Fatalf("per-node model writes = %s / %s", rowA.Value, rowB.Value)
	}
	if got := catalog.callCount(); got != 2 {
		t.Fatalf("catalog calls = %d, want 2 (one per distinct target model)", got)
	}
}

func TestModelSwitch_CapabilityUnavailableFailsClosed(t *testing.T) {
	cases := []struct {
		name    string
		catalog api.ModelCatalog
	}{
		{
			name:    "目录返回哨兵错误",
			catalog: &fakeModelCatalog{err: api.ErrCapabilityUnavailable},
		},
		{
			name:    "目录返回其它错误",
			catalog: &fakeModelCatalog{err: errors.New("directory down")},
		},
		{
			name:    "缺目录时恒失败兜底",
			catalog: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCatalogFixture(t, tc.catalog)
			nodeID := f.createNodeOf("image", map[string]json.RawMessage{
				"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"4:3"`),
			})
			before := f.store.Revision(f.principal.UserID, f.canvasID)
			err := f.applyErr(f.switchModelCmd(nodeID, "model-B"))
			assertReason(t, err, api.ReasonCapabilityUnavailable)
			if f.store.Revision(f.principal.UserID, f.canvasID) != before {
				t.Fatal("能力不可用时整条命令必须不落库")
			}
			row, ok := f.store.Field(f.principal.UserID, f.canvasID, nodeID, "settings.ratio")
			if !ok || jsonStringField(t, row.Value) != "4:3" {
				t.Fatalf("失败后旧值被改动: %+v (ok=%v)", row, ok)
			}
		})
	}
}

func TestModelSwitch_CapabilityUnavailableWrapsSentinel(t *testing.T) {
	catalog := &fakeModelCatalog{err: api.ErrCapabilityUnavailable}
	f := newCatalogFixture(t, catalog)
	nodeID := f.createNodeOf("image", map[string]json.RawMessage{"model": json.RawMessage(`"model-A"`)})
	err := f.applyErr(f.switchModelCmd(nodeID, "model-B"))
	if !errors.Is(err, api.ErrCapabilityUnavailable) {
		t.Fatalf("错误链未保留 ErrCapabilityUnavailable: %v", err)
	}
}

func TestNoModelSwitch_BehaviorUnchanged(t *testing.T) {
	// 节点没有 model：写 A 类字段不触碰能力目录（无法判定 → 不判），行为与原静态写入一致。
	catalog := &fakeModelCatalog{err: errors.New("directory down")}
	f := newCatalogFixture(t, catalog)
	nodeID := f.createNodeOf("image", map[string]json.RawMessage{
		"ratio": json.RawMessage(`"4:3"`),
	})
	rec := f.apply(f.setField(nodeID, "ratio", `"16:9"`, 0))
	if len(rec.Changes) != 1 {
		t.Fatalf("changes = %+v", rec.Changes)
	}
	op := rec.Changes[0]
	if got := jsonStringField(t, op.Fields["ratio"]); got != "16:9" {
		t.Fatalf("ratio = %q, want 16:9", got)
	}
	if len(op.Notes) != 0 {
		t.Fatalf("普通写入不应产生 notes: %+v", op.Notes)
	}
	if got := catalog.callCount(); got != 0 {
		t.Fatalf("无 model 节点不应调用 catalog，实际 %d 次", got)
	}
}

func TestExplicitSettingWriteValidatedAgainstCurrentModel(t *testing.T) {
	catalog := &fakeModelCatalog{caps: map[string]api.ModelCapability{
		"model-A": modelCapability("model-A", map[string]api.ModelOptionCapability{
			"ratio": enumOption([]string{"1:1", "16:9"}, "1:1"),
		}),
	}}
	f := newCatalogFixture(t, catalog)
	nodeID := f.createNodeOf("image", map[string]json.RawMessage{
		"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"1:1"`),
	})

	// 当前模型支持的显式值：成功落库，catalog 按当前模型调用一次。
	rec := f.apply(f.setField(nodeID, "ratio", `"16:9"`, 0))
	row, ok := f.store.Field(f.principal.UserID, f.canvasID, nodeID, "settings.ratio")
	if !ok || string(row.Value) != `"16:9"` || row.Version != rec.Revision {
		t.Fatalf("supported explicit ratio not landed: %+v (ok=%v)", row, ok)
	}
	if got := catalog.callCount(); got != 1 {
		t.Fatalf("catalog calls = %d, want 1", got)
	}

	// 当前模型不支持的显式值：unsupported_value，不落库、不覆盖旧值。
	before := f.store.Revision(f.principal.UserID, f.canvasID)
	err := f.applyErr(f.setField(nodeID, "ratio", `"4:3"`, 0))
	assertReason(t, err, api.ReasonUnsupportedValue)
	if f.store.Revision(f.principal.UserID, f.canvasID) != before {
		t.Fatal("unsupported explicit value must not commit")
	}
	row, _ = f.store.Field(f.principal.UserID, f.canvasID, nodeID, "settings.ratio")
	if string(row.Value) != `"16:9"` {
		t.Fatalf("old ratio changed after rejected write: %s", row.Value)
	}
}

func TestExplicitSettingWriteFailsClosedWhenCurrentModelUnavailable(t *testing.T) {
	catalog := &fakeModelCatalog{err: errors.New("directory down")}
	f := newCatalogFixture(t, catalog)
	nodeID := f.createNodeOf("image", map[string]json.RawMessage{
		"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"1:1"`),
	})
	before := f.store.Revision(f.principal.UserID, f.canvasID)
	err := f.applyErr(f.setField(nodeID, "ratio", `"16:9"`, 0))
	assertReason(t, err, api.ReasonCapabilityUnavailable)
	if f.store.Revision(f.principal.UserID, f.canvasID) != before {
		t.Fatal("capability unavailable must not commit")
	}
}

func TestModelSwitch_IdempotentReplayReturnsOriginalReceipt(t *testing.T) {
	catalog := &fakeModelCatalog{caps: map[string]api.ModelCapability{
		"model-B": modelCapability("model-B", map[string]api.ModelOptionCapability{
			"ratio": enumOption([]string{"1:1", "16:9"}, "1:1"),
		}),
	}}
	f := newCatalogFixture(t, catalog)
	nodeID := f.createNodeOf("image", map[string]json.RawMessage{
		"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"16:9"`),
	})
	cmd := f.switchModelCmd(nodeID, "model-B")
	first := f.apply(cmd)
	second := f.apply(cmd)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("幂等重放回执不同：first=%+v second=%+v", first, second)
	}
	if len(second.Changes) != 1 {
		t.Fatalf("重放应返回原回执: %+v", second)
	}
	if got := catalog.callCount(); got != 1 {
		t.Fatalf("幂等重放不应再解析能力，catalog 调用 %d 次", got)
	}
}
