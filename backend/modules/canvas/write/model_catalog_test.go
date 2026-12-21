package write

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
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

func TestModelSwitch_ReconcileAClassFields(t *testing.T) {
	cases := []struct {
		name       string
		initial     map[string]json.RawMessage
		directSeeds map[string]json.RawMessage // 绕过静态枚举校验直接种的值（如 auto 哨兵）
		cap         api.ModelCapability
		extraWrite  []api.FieldWrite
		wantFields  map[string]string // 落库后期望的字段值（扁平 key → JSON 字符串）
		wantNotes   map[string]string // 扁平 key → 期望 note reason
	}{
		{
			name: "不支持的 ratio/size 回退到能力默认并记 note",
			initial: map[string]json.RawMessage{
				"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"4:3"`), "size": json.RawMessage(`"512x512"`), "sizeSource": json.RawMessage(`"manual"`),
			},
			cap: modelCapability("model-B", map[string]api.ModelOptionCapability{
				"ratio": enumOption([]string{"1:1", "16:9"}, "1:1"),
				"size":  enumOption([]string{"1024x1024"}, "1024x1024"),
			}),
			wantFields: map[string]string{"ratio": "1:1", "size": "1024x1024"},
			wantNotes:  map[string]string{"ratio": "capability_reconcile", "size": "capability_reconcile"},
		},
		{
			name: "新模型支持的旧值原样保留",
			initial: map[string]json.RawMessage{
				"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"4:3"`),
			},
			cap: modelCapability("model-B", map[string]api.ModelOptionCapability{
				"ratio": enumOption([]string{"4:3", "1:1"}, "1:1"),
			}),
			wantFields: map[string]string{"ratio": "4:3"},
			wantNotes:  map[string]string{},
		},
		{
			name: "本命令显式给出的 ratio 不被回退",
			initial: map[string]json.RawMessage{
				"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"4:3"`),
			},
			cap: modelCapability("model-B", map[string]api.ModelOptionCapability{
				"ratio": enumOption([]string{"1:1"}, "1:1"),
			}),
			extraWrite: []api.FieldWrite{{NodeID: "", Path: "ratio", Value: json.RawMessage(`"16:9"`)}},
			wantFields: map[string]string{"ratio": "16:9"},
			wantNotes:  map[string]string{},
		},
		{
			name: "sizeSource=reference 跳过尺寸归一",
			initial: map[string]json.RawMessage{
				"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"4:3"`), "size": json.RawMessage(`"512x512"`), "sizeSource": json.RawMessage(`"reference"`),
			},
			cap: modelCapability("model-B", map[string]api.ModelOptionCapability{
				"ratio": enumOption([]string{"1:1"}, "1:1"),
				"size":  enumOption([]string{"1024x1024"}, "1024x1024"),
			}),
			wantFields: map[string]string{"ratio": "4:3", "size": "512x512"},
			wantNotes:  map[string]string{},
		},
		{
			name: "auto 哨兵值原样保留",
			initial: map[string]json.RawMessage{
				"model": json.RawMessage(`"model-A"`),
			},
			// auto 不在 ratio 静态枚举里，直接种字段行模拟历史草稿值。
			directSeeds: map[string]json.RawMessage{"ratio": json.RawMessage(`"auto"`)},
			cap: modelCapability("model-B", map[string]api.ModelOptionCapability{
				"ratio": enumOption([]string{"1:1"}, "1:1"),
			}),
			wantFields: map[string]string{"ratio": "auto"},
			wantNotes:  map[string]string{},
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

			extra := append([]api.FieldWrite(nil), tc.extraWrite...)
			for i := range extra {
				extra[i].NodeID = nodeID
			}
			rec := f.apply(f.switchModelCmd(nodeID, "model-B", extra...))

			// 归一派生值与显式值进同一个 ChangeOp、同一个 revision。
			if len(rec.Changes) != 1 || rec.Changes[0].NodeID != nodeID {
				t.Fatalf("changes = %+v", rec.Changes)
			}
			op := rec.Changes[0]
			if op.Seq != rec.Revision {
				t.Fatalf("change seq = %d, revision = %d", op.Seq, rec.Revision)
			}
			for key, want := range tc.wantFields {
				// 保留值（支持 / auto / 显式 / 参考跳过）不重写、不进 changes（08 §3.2 保留优先）；
				// 只有实际发生归一的键才进 ChangeOp.Fields 并带 note。
				if _, reconciled := tc.wantNotes[key]; reconciled {
					if got := jsonStringField(t, op.Fields[key]); got != want {
						t.Fatalf("change 字段 %s = %q, want %q", key, got, want)
					}
				}
				row, ok := f.store.Field(f.principal.UserID, f.canvasID, nodeID, "settings."+key)
				if !ok || jsonStringField(t, row.Value) != want {
					t.Fatalf("落库字段 settings.%s = %+v (ok=%v), want %q", key, row, ok, want)
				}
				if _, reconciled := tc.wantNotes[key]; reconciled && row.Version != rec.Revision {
					t.Fatalf("归一字段 settings.%s version = %d, want %d", key, row.Version, rec.Revision)
				}
			}
			if len(op.Notes) != len(tc.wantNotes) {
				t.Fatalf("notes = %+v, want keys %v", op.Notes, tc.wantNotes)
			}
			for field, wantReason := range tc.wantNotes {
				n, ok := noteFor(op.Notes, field)
				if !ok || n.Reason != wantReason {
					t.Fatalf("note[%s] = %+v (ok=%v), want reason %q", field, n, ok, wantReason)
				}
			}
			// 归一派生值不进 bodyHash：catalog 只被调用一次。
			if got := catalog.callCount(); got != 1 {
				t.Fatalf("catalog 调用 %d 次，want 1", got)
			}
		})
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
	// 目录会报错，但没有 model 变更的命令不得触碰它。
	catalog := &fakeModelCatalog{err: errors.New("directory down")}
	f := newCatalogFixture(t, catalog)
	nodeID := f.createNodeOf("image", map[string]json.RawMessage{
		"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"4:3"`),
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
		t.Fatalf("无 model 变更不应产生 reconcile notes: %+v", op.Notes)
	}
	if got := catalog.callCount(); got != 0 {
		t.Fatalf("无 model 变更却调用 catalog %d 次", got)
	}
}

func TestModelSwitch_IdempotentReplayReturnsOriginalReceipt(t *testing.T) {
	catalog := &fakeModelCatalog{caps: map[string]api.ModelCapability{
		"model-B": modelCapability("model-B", map[string]api.ModelOptionCapability{
			"ratio": enumOption([]string{"1:1"}, "1:1"),
		}),
	}}
	f := newCatalogFixture(t, catalog)
	nodeID := f.createNodeOf("image", map[string]json.RawMessage{
		"model": json.RawMessage(`"model-A"`), "ratio": json.RawMessage(`"4:3"`),
	})
	cmd := f.switchModelCmd(nodeID, "model-B")
	first := f.apply(cmd)
	second := f.apply(cmd)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("幂等重放回执不同：first=%+v second=%+v", first, second)
	}
	if len(second.Changes) != 1 || len(second.Changes[0].Notes) != 1 {
		t.Fatalf("重放应返回原回执（含 note）: %+v", second)
	}
	if got := catalog.callCount(); got != 1 {
		t.Fatalf("幂等重放不应再解析能力，catalog 调用 %d 次", got)
	}
}
