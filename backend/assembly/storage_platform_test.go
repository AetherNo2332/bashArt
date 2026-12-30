package assembly_test

import (
	"bytes"
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bashart/backend/assembly"
	assetsapi "bashart/backend/capability/assets/api"
	identityapi "bashart/backend/capability/identity/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/outbound"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

func newPlatformStorageGraph(t *testing.T) *assembly.Platform {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "platform-storage.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}
	objects := newMemObjects()
	outboundClient, err := outbound.New(outbound.Deps{Policy: outbound.Policy{
		AllowPrivate: true, AllowInsecure: true, MaxBodyBytes: 64 << 20, Timeout: time.Minute,
	}})
	if err != nil {
		t.Fatal(err)
	}
	graph, err := assembly.BuildPlatform(assembly.PlatformDeps{Workbench: assembly.WorkbenchDeps{
		Slice1: assembly.Slice1Deps{
			DB:            db,
			SQLDialect:    "sqlite",
			KV:            newMemKV(),
			Now:           time.Now,
			NewID:         slice2ASeqIDs(),
			CredentialKey: bytes.Repeat([]byte("k"), 32),
			Assets: assembly.AssetsDeps{
				Objects: objects,
				Local:   objects,
				SealKey: bytes.Repeat([]byte("s"), 32),
				LocationDriverBuilder: func(cfg assembly.PlacementDriverConfig, _ assembly.StorageTuning) (assembly.Objects, error) {
					return objects, nil
				},
			},
			Identity: assembly.IdentityDeps{
				Providers: []identityapi.OAuthProvider{{
					Name: "test-oidc", AuthorizeURL: "https://id.example.com/authorize",
					TokenURL: "https://id.example.com/token", UserInfoURL: "https://id.example.com/userinfo",
					RedirectURL: "https://app.example.com/callback", ClientID: "cid", ClientSecret: "csecret", Scopes: "openid",
				}},
				Scopes:    []string{"user", "asset", "audit", "settings", "workbench", "project", "drama", "agent", "canvas"},
				GrantKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
				Outbound:  outboundClient,
			},
			Billing: assembly.BillingDeps{Provider: "test-provider"},
		},
	}})
	if err != nil {
		t.Fatalf("BuildPlatform: %v", err)
	}
	return graph
}

func savePlatformStorage(t *testing.T, graph *assembly.Platform, actorID, bucket, accessKeyID, secret string) {
	t.Helper()
	ctx := context.Background()
	masked, err := graph.Slice1.Policy.MaskedPlatformStorageConfig(ctx)
	if err != nil {
		t.Fatalf("MaskedPlatformStorageConfig: %v", err)
	}
	_, err = graph.Slice1.Policy.SavePlatformStorageConfig(ctx, actorID, policysettingsapi.PlatformStorageConfigInput{
		Driver:          "s3",
		Bucket:          bucket,
		Endpoint:        "https://s3.example.com",
		Region:          "us-east-1",
		AccessKeyID:     accessKeyID,
		AccessKeySecret: secret,
	}, masked.Revision)
	if err != nil {
		t.Fatalf("SavePlatformStorageConfig: %v", err)
	}
}

// The persisted platform configuration is mirrored onto one active platform
// placement snapshot; a replay of the same digest stays on the same row, and a
// new digest keeps the previous row inactive instead of deleting it.
func TestPlatformLocation_ReconcilesPersistedStorageIdempotently(t *testing.T) {
	ctx := context.Background()
	graph := newPlatformStorageGraph(t)

	savePlatformStorage(t, graph, "admin", "bucket-1", "ak-1", "sk-1")
	if err := graph.Slice1.ReconcilePlatformLocation(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	snap, ok, err := graph.Slice1.Assets.ActivePlatformSnapshot(ctx)
	if err != nil || !ok {
		t.Fatalf("active snapshot: ok=%v err=%v", ok, err)
	}
	if snap.Bucket != "bucket-1" || snap.Provider != "s3" {
		t.Fatalf("snapshot = %+v", snap)
	}
	if !strings.HasPrefix(snap.Credentials, "enc:v1:") {
		t.Fatalf("snapshot credential copy is not sealed: %q", snap.Credentials)
	}

	// Replaying the same digest refreshes in place: no second row appears.
	if err := graph.Slice1.ReconcilePlatformLocation(ctx); err != nil {
		t.Fatalf("reconcile replay: %v", err)
	}
	rows, err := graph.Slice1.Assets.ListLocations(ctx, assetsapi.LocationFilter{Scope: assetsapi.LocationScopePlatform})
	if err != nil {
		t.Fatalf("list locations: %v", err)
	}
	if len(rows) != 1 || !rows[0].Active {
		t.Fatalf("platform rows after replay = %+v", rows)
	}

	// A new digest deactivates the previous sibling without deleting it.
	savePlatformStorage(t, graph, "admin", "bucket-2", "ak-1", "sk-1")
	if err := graph.Slice1.ReconcilePlatformLocation(ctx); err != nil {
		t.Fatalf("reconcile second digest: %v", err)
	}
	rows, err = graph.Slice1.Assets.ListLocations(ctx, assetsapi.LocationFilter{Scope: assetsapi.LocationScopePlatform})
	if err != nil {
		t.Fatalf("list locations: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("platform rows = %+v, want the old snapshot retained inactive", rows)
	}
	activeCount := 0
	for i := range rows {
		if rows[i].Active {
			activeCount++
		}
	}
	if activeCount != 1 {
		t.Fatalf("active platform rows = %d, want exactly one", activeCount)
	}

	snap, ok, err = graph.Slice1.Assets.ActivePlatformSnapshot(ctx)
	if err != nil || !ok || snap.Bucket != "bucket-2" {
		t.Fatalf("active snapshot after switch = %+v ok=%v err=%v", snap, ok, err)
	}
}

// With no persisted storage.system row, startup leaves the env bootstrap path
// untouched and does not seed a platform placement snapshot.
func TestPlatformLocation_AbsentRowLeavesPlacementTableUntouched(t *testing.T) {
	ctx := context.Background()
	graph := newPlatformStorageGraph(t)
	rows, err := graph.Slice1.Assets.ListLocations(ctx, assetsapi.LocationFilter{Scope: assetsapi.LocationScopePlatform})
	if err != nil {
		t.Fatalf("list locations: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("platform rows = %+v, want none before any persisted config", rows)
	}
}
