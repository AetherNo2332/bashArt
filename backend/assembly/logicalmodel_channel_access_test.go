package assembly_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/assembly"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	identityapi "bashart/backend/capability/identity/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	"bashart/backend/foundation/outbound"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

type stubAccessReader struct {
	access channeladminapi.ChannelModelAccess
	err    error
}

func (s stubAccessReader) ChannelModelAccess(context.Context, string) (channeladminapi.ChannelModelAccess, error) {
	return s.access, s.err
}

func TestNewLogicalModelChannelAccess_TranslatesPortAndFailsClosed(t *testing.T) {
	ctx := context.Background()
	if _, err := assembly.NewLogicalModelChannelAccess(nil).ChannelAccess(ctx, "cm-1"); err == nil {
		t.Fatal("nil access reader was accepted")
	}
	readErr := errors.New("channel access read failed")
	if _, err := assembly.NewLogicalModelChannelAccess(stubAccessReader{err: readErr}).ChannelAccess(ctx, "cm-1"); !errors.Is(err, readErr) {
		t.Fatalf("read failure = %v, want propagated error", err)
	}
	if _, err := assembly.NewLogicalModelChannelAccess(stubAccessReader{err: channeladminapi.ErrNotFound}).ChannelAccess(ctx, "cm-1"); !errors.Is(err, logicalmodelapi.ErrNotFound) {
		t.Fatalf("not-found translation = %v, want logicalmodel ErrNotFound", err)
	}
	const caps = `{"ratios":{"control":"select","kind":"ratio","values":["16:9","1:1"]}}`
	access, err := assembly.NewLogicalModelChannelAccess(stubAccessReader{access: channeladminapi.ChannelModelAccess{
		ChannelID: "ch-1", ChannelModelEnabled: true, ChannelEnabled: true, CapabilityConfig: json.RawMessage(caps),
	}}).ChannelAccess(ctx, "cm-1")
	if err != nil || access.ChannelID != "ch-1" || !access.ChannelModelEnabled || !access.ChannelEnabled || string(access.CapabilityConfig) != caps {
		t.Fatalf("translated access = %+v err=%v", access, err)
	}
}

// TestLogicalModelChannelAccess_WiringPreservesRouting proves the assembled
// channeladmin -> assembly adapter -> logicalmodel routing port preserves the
// original routing semantics on the real SQLite schema: enabled facts flow
// through, disabled rows, out-of-scope channels and soft-deleted rows drop the
// route, and resolution returns ErrNoRoute.
func TestLogicalModelChannelAccess_WiringPreservesRouting(t *testing.T) {
	ctx := context.Background()
	fixedNow := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "logicalmodel-access.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}
	outboundClient, err := outbound.New(outbound.Deps{Policy: outbound.Policy{
		AllowPrivate: true, AllowInsecure: true, MaxBodyBytes: 64 << 20, Timeout: time.Minute,
	}})
	if err != nil {
		t.Fatal(err)
	}
	objects := newMemObjects()
	deps := assembly.WorkbenchDeps{
		Slice1: assembly.Slice1Deps{
			DB: db, SQLDialect: "sqlite", KV: newMemKV(), Now: func() time.Time { return fixedNow }, NewID: slice2ASeqIDs(),
			Assets: assembly.AssetsDeps{Objects: objects, Local: objects, SealKey: bytes.Repeat([]byte("s"), 32)},
			Identity: assembly.IdentityDeps{
				Providers: []identityapi.OAuthProvider{{
					Name: "test-oidc", AuthorizeURL: "https://id.example.com/authorize",
					TokenURL: "https://id.example.com/token", UserInfoURL: "https://id.example.com/userinfo",
					RedirectURL: "https://app.example.com/callback", ClientID: "cid", ClientSecret: "csecret", Scopes: "openid",
				}},
				Scopes:    []string{"user", "asset", "audit", "settings", "workbench"},
				GrantKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
				Outbound:  outboundClient,
			},
			Billing: assembly.BillingDeps{Provider: "test-provider"},
		},
		AllowInsecureChannelBaseURL: true,
	}
	graph, err := assembly.BuildWorkbench(deps)
	if err != nil {
		t.Fatalf("BuildWorkbench: %v", err)
	}
	session, err := graph.Slice1.Identity.Register(ctx, "accessadmin", "access@example.com", "correct-horse", "Access")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	actor := session.UserID

	channel, err := graph.ChannelAdmin.CreateChannel(ctx, actor, channeladminapi.ChannelWrite{
		Name: "Primary", BaseURL: "https://api.example.com", APIKey: "k",
		Models: []string{}, RetiredModels: []string{}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	channelModel, err := graph.ChannelAdmin.SaveChannelModel(ctx, actor, channeladminapi.ChannelModelWrite{
		ChannelID: channel.ID, ModelKey: "video-1", Capability: "video", Protocol: "video.ark",
		Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save channel model: %v", err)
	}
	if _, err := graph.LogicalModel.Create(ctx, actor, logicalmodelapi.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000,
		PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, ModelOverrides: []logicalmodelapi.GroupOverride{},
	}); err != nil {
		t.Fatalf("create default group: %v", err)
	}
	model, err := graph.LogicalModel.CreateModel(ctx, actor, logicalmodelapi.LogicalModel{
		Code: "video-logical", Name: "Video Logical", Capability: "video", Enabled: true,
	})
	if err != nil {
		t.Fatalf("create logical model: %v", err)
	}
	revision, err := graph.LogicalModel.PublishRevision(ctx, actor, model.ID, json.RawMessage(`{"capability":"video"}`), json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("publish revision: %v", err)
	}
	if _, err := graph.LogicalModel.SaveRoute(ctx, actor, logicalmodelapi.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: channelModel.ID,
		Enabled: true, Priority: 10, Weight: 100,
	}); err != nil {
		t.Fatalf("save route: %v", err)
	}

	resolved, err := graph.LogicalModel.Resolve(ctx, model.ID, "default", 7)
	if err != nil || resolved.ChannelID != channel.ID || resolved.ChannelModelID != channelModel.ID {
		t.Fatalf("resolve = %+v err=%v", resolved, err)
	}
	candidates, err := graph.LogicalModel.Candidates(ctx, model.ID, "default")
	if err != nil || len(candidates) != 1 || candidates[0].ChannelID != channel.ID ||
		!candidates[0].ChannelEnabled || !candidates[0].ChannelModelEnabled {
		t.Fatalf("candidates = %+v err=%v", candidates, err)
	}

	if _, err := graph.ChannelAdmin.UpdateChannelEnabled(ctx, actor, channel.ID, false); err != nil {
		t.Fatalf("disable channel: %v", err)
	}
	if _, err := graph.LogicalModel.Resolve(ctx, model.ID, "default", 7); !errors.Is(err, logicalmodelapi.ErrNoRoute) {
		t.Fatalf("resolve with disabled channel = %v, want ErrNoRoute", err)
	}
	if _, err := graph.ChannelAdmin.UpdateChannelEnabled(ctx, actor, channel.ID, true); err != nil {
		t.Fatalf("re-enable channel: %v", err)
	}

	if _, err := graph.ChannelAdmin.SaveChannelModel(ctx, actor, channeladminapi.ChannelModelWrite{
		ChannelID: channelModel.ChannelID, ModelKey: channelModel.ModelKey, Capability: channelModel.Capability,
		Protocol: channelModel.Protocol, Enabled: false,
	}); err != nil {
		t.Fatalf("disable channel model: %v", err)
	}
	if _, err := graph.LogicalModel.Resolve(ctx, model.ID, "default", 7); !errors.Is(err, logicalmodelapi.ErrNoRoute) {
		t.Fatalf("resolve with disabled channel model = %v, want ErrNoRoute", err)
	}
	if _, err := graph.ChannelAdmin.SaveChannelModel(ctx, actor, channeladminapi.ChannelModelWrite{
		ChannelID: channelModel.ChannelID, ModelKey: channelModel.ModelKey, Capability: channelModel.Capability,
		Protocol: channelModel.Protocol, Enabled: true,
	}); err != nil {
		t.Fatalf("re-enable channel model: %v", err)
	}

	if _, err := db.ExecContext(ctx, `UPDATE model_channels SET scope='custom' WHERE id=?`, channel.ID); err != nil {
		t.Fatalf("set custom channel scope: %v", err)
	}
	if _, err := graph.LogicalModel.Resolve(ctx, model.ID, "default", 7); !errors.Is(err, logicalmodelapi.ErrNoRoute) {
		t.Fatalf("resolve with non-system channel = %v, want ErrNoRoute", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE model_channels SET scope='system' WHERE id=?`, channel.ID); err != nil {
		t.Fatalf("restore system channel scope: %v", err)
	}
	if _, err := graph.LogicalModel.Resolve(ctx, model.ID, "default", 7); err != nil {
		t.Fatalf("resolve after restoring system scope: %v", err)
	}

	if err := graph.ChannelAdmin.DeleteChannel(ctx, actor, channel.ID); err != nil {
		t.Fatalf("delete channel: %v", err)
	}
	if _, err := graph.LogicalModel.Resolve(ctx, model.ID, "default", 7); !errors.Is(err, logicalmodelapi.ErrNoRoute) {
		t.Fatalf("resolve after channel delete = %v, want ErrNoRoute", err)
	}
}
