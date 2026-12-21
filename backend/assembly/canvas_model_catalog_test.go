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

	channeladminapi "bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/protocol"
	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	canvasapi "bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
	"bashart/backend/modules/canvas/write"

	_ "modernc.org/sqlite"
)

// catalogTestChannelReader is the narrow fake for the channelmodel port; the
// protocol provider and the adapter under test are both real.
type catalogTestChannelReader struct {
	model channeladminapi.ChannelModel
	err   error
}

func (r catalogTestChannelReader) ChannelModelByID(context.Context, string) (channeladminapi.ChannelModel, error) {
	return r.model, r.err
}

func newCatalogTestProvider(t *testing.T) protocol.CapabilityProvider {
	t.Helper()
	p, err := protocol.New(protocolapi.Deps{})
	if err != nil {
		t.Fatalf("protocol.New: %v", err)
	}
	return p
}

func TestCanvasModelCatalog_MapsManifestCapabilities(t *testing.T) {
	ctx := context.Background()
	provider := newCatalogTestProvider(t)

	catalog := &canvasModelCatalog{
		channels: catalogTestChannelReader{model: channeladminapi.ChannelModel{
			ID: "cm-image", Protocol: "openai-image", Capability: "image",
		}},
		protocol: provider,
	}
	mc, err := catalog.Capabilities(ctx, "cm-image")
	if err != nil {
		t.Fatalf("Capabilities(openai-image): %v", err)
	}
	if mc.ModelID != "cm-image" || mc.Mode != "image" {
		t.Fatalf("header = %+v", mc)
	}
	ratio, ok := mc.Options["ratio"]
	if !ok || ratio.Default != "1:1" || len(ratio.Values) == 0 {
		t.Fatalf("ratio = %+v (ok=%v)", ratio, ok)
	}
	if !containsString(ratio.Values, "4:3") || !containsString(ratio.Values, "21:9") {
		t.Fatalf("ratio values = %v", ratio.Values)
	}
	if mc.Inputs.MaxReferences != 16 || mc.Inputs.MaxBytes != 31457280 {
		t.Fatalf("inputs = %+v", mc.Inputs)
	}
	// size keeps only pixel values; the ratio values in parameters.size never
	// become a size fallback.
	size, ok := mc.Options["size"]
	if !ok || size.Default != "1024x1024" {
		t.Fatalf("size = %+v (ok=%v)", size, ok)
	}
	for _, v := range size.Values {
		if !isPixelSize(v) {
			t.Fatalf("size value %q is not a pixel dimension", v)
		}
	}

	unknown := &canvasModelCatalog{
		channels: catalogTestChannelReader{model: channeladminapi.ChannelModel{Protocol: "not-a-protocol"}},
		protocol: provider,
	}
	if _, err := unknown.Capabilities(ctx, "cm-image"); !errors.Is(err, canvasapi.ErrCapabilityUnavailable) {
		t.Fatalf("unknown protocol err = %v", err)
	}
	noProtocol := &canvasModelCatalog{
		channels: catalogTestChannelReader{model: channeladminapi.ChannelModel{}},
		protocol: provider,
	}
	if _, err := noProtocol.Capabilities(ctx, "cm-image"); !errors.Is(err, canvasapi.ErrCapabilityUnavailable) {
		t.Fatalf("empty protocol err = %v", err)
	}
	missing := &canvasModelCatalog{
		channels: catalogTestChannelReader{err: errors.New("no such row")},
		protocol: provider,
	}
	if _, err := missing.Capabilities(ctx, "nope"); !errors.Is(err, canvasapi.ErrCapabilityUnavailable) {
		t.Fatalf("missing model err = %v", err)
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
// adapter over a real channeladmin store and a real protocol manifest catalog.
func catalogTestWriteCore(t *testing.T, protocolID string) (*write.Applier, *contracttest.MemoryStore, string) {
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
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.ExecContext(ctx, `INSERT INTO model_channels
		(id, scope, enabled, name, base_url, api_key, models_json, retired_models_json, headers_json, created_at, updated_at)
		VALUES ('ch-catalog', 'system', 1, 'catalog-test', 'https://example.com', 'k', '[]', '[]', '{}', ?, ?)`, now, now); err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO channel_models
		(id, channel_id, model_key, provider_model_key, capability, protocol, enabled, created_at, updated_at)
		VALUES ('cm-catalog', 'ch-catalog', 'catalog-model', 'catalog-model', 'image', ?, 1, ?, ?)`, protocolID, now, now); err != nil {
		t.Fatalf("seed channel model: %v", err)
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

// TestCanvasModelCatalog_ReconcilesRatioOnModelSwitch proves the real adapter
// delivers manifest capability facts to the write core: a ratio the new
// protocol does not support falls back to that protocol's default.
func TestCanvasModelCatalog_ReconcilesRatioOnModelSwitch(t *testing.T) {
	applier, store, canvasID := catalogTestWriteCore(t, "openai-image")
	nodeID := catalogTestCreateImageNode(t, applier, store, canvasID)
	// 2:1 is a historical draft value outside both the static enum and the
	// openai-image ratio domain; seed it directly so only reconcile sees it.
	store.PutField("owner-1", canvasID, nodeID, "settings.ratio", json.RawMessage(`"2:1"`), 1)

	cmd := canvasapi.Command{}
	catalogTestSwitch(&cmd, canvasID, nodeID, "cm-catalog")
	cmd.BaseRevision = store.Revision("owner-1", canvasID)
	rec, err := applier.Apply(context.Background(), identityForCatalogTest(), cmd)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(rec.Changes) != 1 {
		t.Fatalf("changes = %+v", rec.Changes)
	}
	notes := rec.Changes[0].Notes
	var found *canvasapi.SettingNote
	for i := range notes {
		if notes[i].Field == "ratio" {
			found = &notes[i]
		}
	}
	if found == nil || found.Reason != "capability_reconcile" || found.From != "2:1" || found.To != "1:1" {
		t.Fatalf("ratio note = %+v, want capability_reconcile 2:1 -> 1:1", found)
	}
	row, ok := store.Field("owner-1", canvasID, nodeID, "settings.ratio")
	if !ok || string(row.Value) != `"1:1"` {
		t.Fatalf("landed ratio = %+v (ok=%v), want 1:1", row, ok)
	}
	if row.Version != rec.Revision {
		t.Fatalf("reconciled field version = %d, want %d", row.Version, rec.Revision)
	}
}

// TestCanvasModelCatalog_CapabilityUnavailableFailsClosed proves a missing
// protocol capability rejects the whole command with reason=capability_unavailable.
func TestCanvasModelCatalog_CapabilityUnavailableFailsClosed(t *testing.T) {
	applier, store, canvasID := catalogTestWriteCore(t, "no-such-protocol")
	nodeID := catalogTestCreateImageNode(t, applier, store, canvasID)
	before := store.Revision("owner-1", canvasID)

	cmd := canvasapi.Command{}
	catalogTestSwitch(&cmd, canvasID, nodeID, "cm-catalog")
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
