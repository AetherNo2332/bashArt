package store

// W1-3 (H-CHANNEL-18) overview read model: per-owner active resource count and
// persisted bytes. Tests run against a real SQLite database built by the real
// migration executor; only active (not sealed) rows count, owners without an
// active resource contribute no entry, and blank/duplicate ids are normalised.

import (
	"context"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

func TestAdminUsage_ByUserIDsActiveAggregation(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t)
	at := sqliteBaseTime()

	// u1 owns two active resources; u2 owns one active resource and one sealed
	// resource that must not count toward the overview. r1/r3 declare no size
	// (size_bytes = 0) so their logical size degrades to StoredBytes; r2 declares
	// a size larger than its persisted bytes.
	seeds := []api.Resource{
		{ID: "r1", UserID: "u1", Kind: "video", ObjectKey: "o1", StoredBytes: 100, UploadKey: "k1", CreatedAt: at},
		{ID: "r2", UserID: "u1", Kind: "image", ObjectKey: "o2", StoredBytes: 200, SizeBytes: 300, UploadKey: "k2", CreatedAt: at.Add(time.Minute)},
		{ID: "r3", UserID: "u2", Kind: "image", ObjectKey: "o3", StoredBytes: 50, UploadKey: "k3", CreatedAt: at},
		{ID: "r4", UserID: "u2", Kind: "video", ObjectKey: "o4", StoredBytes: 999, SizeBytes: 500, UploadKey: "k4", CreatedAt: at},
	}
	for _, r := range seeds {
		if err := s.InsertResource(ctx, r); err != nil {
			t.Fatalf("insert %s: %v", r.ID, err)
		}
	}
	// r4 is sealed for deletion: it is excluded from the active overview.
	rawExec(t, s, `UPDATE resources SET delete_sealed_at = ? WHERE id = ?`,
		"2026-12-14T10:00:00Z", "r4")

	// Blank ids are dropped, duplicates are collapsed, and u3 (no active row)
	// contributes no entry.
	usage, err := s.AdminStorageUsageByUserIDs(ctx, []string{"u1", "u2", "u3", "", "u1", "u2"})
	if err != nil {
		t.Fatalf("usage: %v", err)
	}

	if got := usage["u1"]; got.ResourceCount != 2 || got.StoredBytes != 300 || got.LogicalBytes != 400 {
		t.Fatalf("u1 usage = %+v, want 2 resources / 300 stored / 400 logical", got)
	}
	if got := usage["u2"]; got.ResourceCount != 1 || got.StoredBytes != 50 || got.LogicalBytes != 50 {
		t.Fatalf("u2 usage = %+v, want 1 resource / 50 stored / 50 logical (sealed r4 excluded)", got)
	}
	if _, ok := usage["u3"]; ok {
		t.Fatal("u3 has no active resource and must contribute no entry")
	}
	if _, ok := usage[""]; ok {
		t.Fatal("blank id must not appear in the result")
	}
	if len(usage) != 2 {
		t.Fatalf("usage entries = %d, want 2", len(usage))
	}

	// An empty input returns an empty map, never a nil map or an error.
	empty, err := s.AdminStorageUsageByUserIDs(ctx, nil)
	if err != nil {
		t.Fatalf("usage empty: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty usage = %+v, want empty map", empty)
	}
}
