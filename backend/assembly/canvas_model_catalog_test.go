package assembly

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	logicalmodelstore "bashart/backend/capability/logicalmodel/store"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	canvasapi "bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
	"bashart/backend/modules/canvas/write"

	_ "modernc.org/sqlite"
)

// catalogTestReader is the narrow fake for the logicalmodel port; the adapter
// under test is real.
type catalogTestReader struct {
	models    map[string]logicalmodelapi.LogicalModel
	revisions map[string]logicalmodelapi.Revision
	err       error
}

func (r catalogTestReader) Model(_ context.Context, id string) (logicalmodelapi.LogicalModel, error) {
	if r.err != nil {
		return logicalmodelapi.LogicalModel{}, r.err
	}
	m, ok := r.models[id]
	if !ok {
		return logicalmodelapi.LogicalModel{}, errors.New("not found")
	}
	return m, nil
}

func (r catalogTestReader) ModelByCode(_ context.Context, code string) (logicalmodelapi.LogicalModel, error) {
	if r.err != nil {
		return logicalmodelapi.LogicalModel{}, r.err
	}
	for _, m := range r.models {
		if m.Code == code {
			return m, nil
		}
	}
	return logicalmodelapi.LogicalModel{}, errors.New("not found")
}

func (r catalogTestReader) Revision(_ context.Context, id string) (logicalmodelapi.Revision, error) {
	if r.err != nil {
		return logicalmodelapi.Revision{}, r.err
	}
	rev, ok := r.revisions[id]
	if !ok {
		return logicalmodelapi.Revision{}, errors.New("not found")
	}
	return rev, nil
}

func TestCanvasModelCatalog_MapsPublishedCapabilities(t *testing.T) {
	ctx := context.Background()
	spec, _ := json.Marshal(map[string]any{
		"version": 1, "capability": "image", "operations": []string{"text_to_image"},
		"options": map[string]any{
			"ratio":      map[string]any{"values": []string{"1:1", "16:9", "4:3", "21:9"}},
			"quality":    map[string]any{"values": []string{"low", "high"}},
			"resolution": map[string]any{"values": []string{"1k", "2k"}},
			"count":      map[string]any{"min": 1, "max": 4},
		},
		"resolutions": []map[string]any{{"name": "preset-a", "width": 1280, "height": 720}},
	})
	model := logicalmodelapi.LogicalModel{
		ID: "lm-image", Code: "canvas-image", Capability: "image", Enabled: true, ActiveRevisionID: "rev-1",
	}
	catalog := &canvasModelCatalog{models: catalogTestReader{
		models: map[string]logicalmodelapi.LogicalModel{"lm-image": model},
		revisions: map[string]logicalmodelapi.Revision{"rev-1": {
			ID: "rev-1", LogicalModelID: "lm-image", CapabilitySpec: json.RawMessage(spec),
			DefaultOptions: json.RawMessage(`{"ratio":"1:1","quality":"high","resolution":"2k"}`),
		}},
	}}

	// 既支持 logical model id，也支持公共模型 code。
	for _, ref := range []string{"lm-image", "canvas-image"} {
		mc, err := catalog.Capabilities(ctx, ref)
		if err != nil {
			t.Fatalf("Capabilities(%s): %v", ref, err)
		}
		if mc.ModelID != ref || mc.Mode != "image" {
			t.Fatalf("header = %+v", mc)
		}
		ratio, ok := mc.Options["ratio"]
		if !ok || ratio.Default != "1:1" || len(ratio.Values) == 0 {
			t.Fatalf("ratio = %+v (ok=%v)", ratio, ok)
		}
		if !containsString(ratio.Values, "4:3") || !containsString(ratio.Values, "21:9") {
			t.Fatalf("ratio values = %v", ratio.Values)
		}
		quality, ok := mc.Options["quality"]
		if !ok || quality.Default != "high" || !containsString(quality.Values, "low") {
			t.Fatalf("quality = %+v (ok=%v)", quality, ok)
		}
		resolution, ok := mc.Options["resolution"]
		if !ok || resolution.Default != "2k" || !containsString(resolution.Values, "1k") {
			t.Fatalf("resolution = %+v (ok=%v)", resolution, ok)
		}
		// 通用 options 映射：catalog 里出现的键全部映射，canvas 不维护固定键表。
		count, ok := mc.Options["count"]
		if !ok || count.Min == nil || *count.Min != 1 || count.Max == nil || *count.Max != 4 {
			t.Fatalf("count = %+v (ok=%v)", count, ok)
		}
	}
}

func TestCanvasModelCatalog_MapsResolutionPresetsWhenOptionAbsent(t *testing.T) {
	spec := `{"version":1,"capability":"video","operations":["text_to_video"],"resolutions":[{"name":"720p","width":1280,"height":720}]}`
	catalog := &canvasModelCatalog{models: catalogTestReader{
		models: map[string]logicalmodelapi.LogicalModel{"lm-video": {
			ID: "lm-video", Code: "canvas-video", Capability: "video", Enabled: true, ActiveRevisionID: "rev-v",
		}},
		revisions: map[string]logicalmodelapi.Revision{"rev-v": {
			ID: "rev-v", CapabilitySpec: json.RawMessage(spec), DefaultOptions: json.RawMessage(`{"resolution":"720p"}`),
		}},
	}}
	mc, err := catalog.Capabilities(context.Background(), "lm-video")
	if err != nil {
		t.Fatalf("Capabilities: %v", err)
	}
	resolution, ok := mc.Options["resolution"]
	if !ok || resolution.Default != "720p" || len(resolution.Values) != 1 || resolution.Values[0] != "720p" {
		t.Fatalf("resolution = %+v (ok=%v)", resolution, ok)
	}
}

func TestCanvasModelCatalog_FailsClosed(t *testing.T) {
	ctx := context.Background()
	spec := `{"version":1,"capability":"image","options":{"ratio":{"values":["1:1"]}}}`
	badSpec := json.RawMessage(`{not-json`)
	cases := []struct {
		name   string
		reader catalogTestReader
		ref    string
	}{
		{
			name: "missing model",
			reader: catalogTestReader{
				models:    map[string]logicalmodelapi.LogicalModel{},
				revisions: map[string]logicalmodelapi.Revision{},
			},
			ref: "nope",
		},
		{
			name: "disabled or no active revision",
			reader: catalogTestReader{
				models:    map[string]logicalmodelapi.LogicalModel{"m": {ID: "m", Code: "m", Capability: "image", Enabled: false}},
				revisions: map[string]logicalmodelapi.Revision{},
			},
			ref: "m",
		},
		{
			name: "malformed spec",
			reader: catalogTestReader{
				models: map[string]logicalmodelapi.LogicalModel{"m": {ID: "m", Code: "m", Capability: "image", Enabled: true, ActiveRevisionID: "r"}},
				revisions: map[string]logicalmodelapi.Revision{"r": {
					ID: "r", CapabilitySpec: badSpec,
				}},
			},
			ref: "m",
		},
		{
			name: "empty usable capability",
			reader: catalogTestReader{
				models: map[string]logicalmodelapi.LogicalModel{"m": {ID: "m", Code: "m", Capability: "image", Enabled: true, ActiveRevisionID: "r"}},
				revisions: map[string]logicalmodelapi.Revision{"r": {
					ID: "r", CapabilitySpec: json.RawMessage(`{"version":1,"capability":"image"}`),
				}},
			},
			ref: "m",
		},
		{
			name: "store error",
			reader: catalogTestReader{
				models:    map[string]logicalmodelapi.LogicalModel{},
				revisions: map[string]logicalmodelapi.Revision{},
				err:       errors.New("db down"),
			},
			ref: "m",
		},
	}
	for _, tc := range cases {
		catalog := &canvasModelCatalog{models: tc.reader}
		if _, err := catalog.Capabilities(ctx, tc.ref); !errors.Is(err, canvasapi.ErrCapabilityUnavailable) {
			t.Fatalf("%s: err = %v, want ErrCapabilityUnavailable (spec=%s)", tc.name, err, spec)
		}
	}
	empty := &canvasModelCatalog{}
	if _, err := empty.Capabilities(ctx, "m"); !errors.Is(err, canvasapi.ErrCapabilityUnavailable) {
		t.Fatalf("nil reader err = %v", err)
	}
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

// catalogTestWriteCore wires a real canvas write core with the real catalog
// adapter over a real logicalmodel store (sqlite).
func catalogTestWriteCore(t *testing.T, specJSON, defaultsJSON string) (*write.Applier, *contracttest.MemoryStore, string) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb.Open: %v", err)
	}
	now := time.Now().UTC()
	lmStore, err := logicalmodelstore.New(logicalmodelstore.Deps{DB: handle})
	if err != nil {
		t.Fatalf("logicalmodel store: %v", err)
	}
	model, err := lmStore.SaveModel(ctx, logicalmodelapi.LogicalModel{
		ID: "lm-catalog", Code: "canvas-image", Name: "Canvas Image", Capability: "image",
		Enabled: true, BillingMode: "fixed", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("save model: %v", err)
	}
	if specJSON != "" {
		if _, err := lmStore.PublishRevision(ctx, model.ID, json.RawMessage(specJSON), json.RawMessage(defaultsJSON), "admin", now); err != nil {
			t.Fatalf("publish revision: %v", err)
		}
	}
	catalog, err := newCanvasModelCatalogFromHandle(handle)
	if err != nil {
		t.Fatalf("newCanvasModelCatalogFromHandle: %v", err)
	}
	store := contracttest.NewMemoryStore()
	const canvasID = "cvs-catalog"
	store.SeedCanvas(canvasID, "owner-1", 0)
	applier, err := write.New(write.Deps{
		Store: store, Authorizer: contracttest.AllowAll{},
		ChangeSink: &contracttest.RecordingSink{}, Catalog: catalog,
	})
	if err != nil {
		t.Fatalf("write.New: %v", err)
	}
	return applier, store, canvasID
}

func catalogTestCreateImageNode(t *testing.T, applier *write.Applier, store *contracttest.MemoryStore, canvasID string) string {
	t.Helper()
	cmd := canvasapi.Command{
		CanvasID: canvasID, Surface: canvasapi.SurfaceUser, OpID: "op-create",
		BaseRevision: store.Revision("owner-1", canvasID),
		Creates: []canvasapi.NodeCreate{{Type: "image", Fields: map[string]json.RawMessage{
			"model":  json.RawMessage(`"old-model"`),
			"ratio":  json.RawMessage(`"4:3"`),
			"prompt": json.RawMessage(`"a cat"`),
		}}},
	}
	rec, err := applier.Apply(context.Background(), identityForCatalogTest(), cmd)
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	return rec.Changes[0].NodeID
}

func identityForCatalogTest() identity.Principal {
	return identity.Principal{UserID: "owner-1"}
}

func catalogTestSwitch(cmd *canvasapi.Command, canvasID, nodeID, modelID string) {
	cmd.CanvasID = canvasID
	cmd.Surface = canvasapi.SurfaceUser
	cmd.OpID = "op-switch"
	cmd.BaseRevision = 0
	cmd.FieldWrites = []canvasapi.FieldWrite{{NodeID: nodeID, Path: "model", Value: json.RawMessage(`"` + modelID + `"`)}}
}

// TestCanvasModelCatalog_RejectsUnsupportedRatioOnModelSwitch proves the real
// adapter delivers published logicalmodel capability facts to the write core:
// a ratio the new model does not support rejects the switch with unsupported_value
// and leaves the old model + ratio untouched.
func TestCanvasModelCatalog_RejectsUnsupportedRatioOnModelSwitch(t *testing.T) {
	spec := `{"version":1,"capability":"image","options":{"ratio":{"values":["1:1","16:9"]}}}`
	applier, store, canvasID := catalogTestWriteCore(t, spec, `{"ratio":"1:1"}`)
	nodeID := catalogTestCreateImageNode(t, applier, store, canvasID)
	before := store.Revision("owner-1", canvasID)

	cmd := canvasapi.Command{}
	// 用公共模型 code 引用，验证 code 解析链路。
	catalogTestSwitch(&cmd, canvasID, nodeID, "canvas-image")
	cmd.BaseRevision = before
	_, err := applier.Apply(context.Background(), identityForCatalogTest(), cmd)
	var apiErr *canvasapi.Error
	if !errors.As(err, &apiErr) || apiErr.Reason != canvasapi.ReasonUnsupportedValue {
		t.Fatalf("error = %v (%T), want unsupported_value", err, err)
	}
	if !strings.Contains(err.Error(), "ratio=4:3") {
		t.Fatalf("error text = %q, want offending ratio", err.Error())
	}
	if store.Revision("owner-1", canvasID) != before {
		t.Fatal("rejected model switch must not commit anything")
	}
	row, ok := store.Field("owner-1", canvasID, nodeID, "settings.ratio")
	if !ok || string(row.Value) != `"4:3"` {
		t.Fatalf("old ratio changed on rejected switch: %+v", row)
	}
	modelRow, _ := store.Field("owner-1", canvasID, nodeID, "settings.model")
	if string(modelRow.Value) != `"old-model"` {
		t.Fatalf("old model changed on rejected switch: %+v", modelRow)
	}
}

// TestCanvasModelCatalog_PreservesSupportedRatioOnModelSwitch proves a ratio the
// new model also supports is kept byte-identical (not rewritten).
func TestCanvasModelCatalog_PreservesSupportedRatioOnModelSwitch(t *testing.T) {
	spec := `{"version":1,"capability":"image","options":{"ratio":{"values":["1:1","16:9"]}}}`
	applier, store, canvasID := catalogTestWriteCore(t, spec, `{"ratio":"1:1"}`)
	nodeID := catalogTestCreateImageNode(t, applier, store, canvasID)
	store.PutField("owner-1", canvasID, nodeID, "settings.ratio", json.RawMessage(`"16:9"`), 1)
	beforeRatio, _ := store.Field("owner-1", canvasID, nodeID, "settings.ratio")

	cmd := canvasapi.Command{}
	catalogTestSwitch(&cmd, canvasID, nodeID, "canvas-image")
	cmd.BaseRevision = store.Revision("owner-1", canvasID)
	rec, err := applier.Apply(context.Background(), identityForCatalogTest(), cmd)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(rec.Changes) != 1 {
		t.Fatalf("changes = %+v", rec.Changes)
	}
	if _, rewritten := rec.Changes[0].Fields["ratio"]; rewritten {
		t.Fatalf("supported ratio must not be rewritten: %+v", rec.Changes[0].Fields)
	}
	row, ok := store.Field("owner-1", canvasID, nodeID, "settings.ratio")
	if !ok || string(row.Value) != `"16:9"` || row.Version != beforeRatio.Version {
		t.Fatalf("supported ratio = %+v (ok=%v), before=%+v", row, ok, beforeRatio)
	}
	modelRow, _ := store.Field("owner-1", canvasID, nodeID, "settings.model")
	if string(modelRow.Value) != `"canvas-image"` {
		t.Fatalf("model = %s, want canvas-image", modelRow.Value)
	}
}

// TestCanvasModelCatalog_CapabilityUnavailableFailsClosed proves a missing
// logical model capability rejects the whole command with capability_unavailable.
func TestCanvasModelCatalog_CapabilityUnavailableFailsClosed(t *testing.T) {
	spec := `{"version":1,"capability":"image","options":{"ratio":{"values":["1:1"]}}}`
	applier, store, canvasID := catalogTestWriteCore(t, spec, `{"ratio":"1:1"}`)
	nodeID := catalogTestCreateImageNode(t, applier, store, canvasID)
	before := store.Revision("owner-1", canvasID)

	cmd := canvasapi.Command{}
	catalogTestSwitch(&cmd, canvasID, nodeID, "no-such-model")
	cmd.BaseRevision = before
	_, err := applier.Apply(context.Background(), identityForCatalogTest(), cmd)
	if err == nil {
		t.Fatal("expected capability_unavailable")
	}
	var apiErr *canvasapi.Error
	if !errors.As(err, &apiErr) || apiErr.Reason != canvasapi.ReasonCapabilityUnavailable {
		t.Fatalf("error = %v (%T)", err, err)
	}
	if !strings.Contains(err.Error(), string(canvasapi.ReasonCapabilityUnavailable)) {
		t.Fatalf("error text = %q", err.Error())
	}
	if store.Revision("owner-1", canvasID) != before {
		t.Fatal("unavailable capability must not commit anything")
	}
	row, _ := store.Field("owner-1", canvasID, nodeID, "settings.ratio")
	if string(row.Value) != `"4:3"` {
		t.Fatalf("old ratio changed on failure: %+v", row)
	}
}
