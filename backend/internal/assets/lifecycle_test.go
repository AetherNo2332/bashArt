package assets

import (
	"strings"
	"testing"
)

func TestAssetDeletionPolicy(t *testing.T) {
	if purge, err := AssetDeletionPolicy(true, []string{"ready", "ready"}, "archived"); err != nil || !purge {
		t.Fatalf("AssetDeletionPolicy(purge) = %v, %v", purge, err)
	}
	if purge, err := AssetDeletionPolicy(false, []string{"archived"}, "archived"); err != nil || !purge {
		t.Fatalf("AssetDeletionPolicy(archived) = %v, %v", purge, err)
	}
	if purge, err := AssetDeletionPolicy(false, []string{"ready"}, "archived"); err != nil || purge {
		t.Fatalf("AssetDeletionPolicy(ready) = %v, %v", purge, err)
	}
	if _, err := AssetDeletionPolicy(false, []string{"ready", "ready"}, "archived"); err == nil {
		t.Fatal("AssetDeletionPolicy(multiple non-purge) error = nil")
	}
}

func TestNormalizeAssetDeletionIDs(t *testing.T) {
	ids, err := NormalizeAssetDeletionIDs([]string{" a ", "b", "a", ""})
	if err == nil {
		t.Fatalf("NormalizeAssetDeletionIDs(empty id) = %v, want error", ids)
	}
	ids, err = NormalizeAssetDeletionIDs([]string{" a ", "b", "a"})
	if err != nil {
		t.Fatalf("NormalizeAssetDeletionIDs() error = %v", err)
	}
	if len(ids) != 2 || ids[0] != "a" || ids[1] != "b" {
		t.Fatalf("NormalizeAssetDeletionIDs() = %#v, want [a b]", ids)
	}
	if _, err := NormalizeAssetDeletionIDs(nil); err == nil {
		t.Fatal("NormalizeAssetDeletionIDs(nil) error = nil")
	}
}

func TestArbitrateReferenceSnapshotBlocksBusinessReferences(t *testing.T) {
	result := ArbitrateReferenceSnapshot(ReferenceSnapshot{
		Direct: []DirectReference{
			{ResourceID: "r1", Kind: "素材", ID: "asset-2"},
			{ResourceID: "r2", Kind: "画布", ID: "canvas-1", Title: "主画布"},
			{ResourceID: "outside", Kind: "画布", ID: "canvas-2"},
		},
	}, ArbitrationOptions{
		OwnedIDs:                 []string{"r1", "r2", "r3"},
		AssetKinds:               []string{"素材"},
		DeleteReferenced:         false,
		FinishedTaskStatuses:     []string{"succeeded", "failed", "cancelled"},
		IgnoredFinishedTaskKinds: []string{"任务日志", "任务结果"},
		TaskKind:                 "任务",
	})
	if len(result.DeletableIDs) != 2 || result.DeletableIDs[0] != "r2" || result.DeletableIDs[1] != "r3" {
		t.Fatalf("DeletableIDs = %#v, want [r2 r3] before usage blocking", result.DeletableIDs)
	}
	if len(result.SharedResourceIDs) != 1 || result.SharedResourceIDs[0] != "r1" {
		t.Fatalf("SharedResourceIDs = %#v, want [r1]", result.SharedResourceIDs)
	}
	if len(result.Usages) != 1 || result.Usages[0].Kind != "画布" || result.Usages[0].ID != "canvas-1" {
		t.Fatalf("Usages = %#v, want canvas-1 usage", result.Usages)
	}
	message := OccupiedMessage(result.Usages)
	if !strings.Contains(message, "画布「主画布」") || !strings.Contains(message, "解除引用") {
		t.Fatalf("OccupiedMessage() = %q", message)
	}
}

func TestArbitrateReferenceSnapshotIgnoresFinishedTaskHistory(t *testing.T) {
	result := ArbitrateReferenceSnapshot(ReferenceSnapshot{
		Documents: []DocumentReference{
			{Kind: "任务结果", ID: "task-1", TaskStatus: "succeeded", PrimaryJSON: `{"storageKey":"resource:r1"}`},
			{Kind: "任务", ID: "task-2", TaskStatus: "succeeded", PrimaryJSON: `{"content":"resource:r2"}`, SecondaryJSON: `{"url":"resource:r3"}`},
		},
	}, ArbitrationOptions{
		OwnedIDs:                 []string{"r1", "r2", "r3"},
		AssetKinds:               []string{"素材"},
		FinishedTaskStatuses:     []string{"succeeded", "failed", "cancelled"},
		IgnoredFinishedTaskKinds: []string{"任务日志", "任务结果"},
		TaskKind:                 "任务",
	})
	if len(result.Usages) != 1 || result.Usages[0].ID != "task-2" {
		t.Fatalf("Usages = %#v, want only the succeeded task primary reference", result.Usages)
	}
	if len(result.DeletableIDs) != 3 {
		t.Fatalf("DeletableIDs = %#v, want all resources kept by history", result.DeletableIDs)
	}
}

func TestArbitrateReferenceSnapshotPurgeKeepsSharedAssetsOnly(t *testing.T) {
	result := ArbitrateReferenceSnapshot(ReferenceSnapshot{
		Direct: []DirectReference{
			{ResourceID: "r1", Kind: "素材", ID: "asset-2"},
			{ResourceID: "r2", Kind: "画布", ID: "canvas-1"},
		},
		Documents: []DocumentReference{
			{Kind: "素材", ID: "asset-3", PrimaryJSON: `{"resourceId":"r3"}`},
		},
	}, ArbitrationOptions{
		OwnedIDs:         []string{"r1", "r2", "r3", "r4"},
		AssetKinds:       []string{"素材"},
		DeleteReferenced: true,
	})
	if len(result.Usages) != 0 {
		t.Fatalf("Usages = %#v, want none for purge", result.Usages)
	}
	if len(result.SharedResourceIDs) != 2 {
		t.Fatalf("SharedResourceIDs = %#v, want [r1 r3]", result.SharedResourceIDs)
	}
	if len(result.DeletableIDs) != 2 || result.DeletableIDs[0] != "r2" || result.DeletableIDs[1] != "r4" {
		t.Fatalf("DeletableIDs = %#v, want [r2 r4]", result.DeletableIDs)
	}
}

func TestOccupiedMessageDeduplicatesAndLimits(t *testing.T) {
	usages := []ResourceUsage{
		{Kind: "画布", ID: "1", Title: "A"}, {Kind: "画布", ID: "1", Title: "A"},
		{Kind: "任务", ID: "2"}, {Kind: "项目", ID: "3"}, {Kind: "短剧", ID: "4"},
	}
	message := OccupiedMessage(usages)
	if !strings.Contains(message, "等 4 处") {
		t.Fatalf("OccupiedMessage() = %q, want deduplicated total", message)
	}
	if OccupiedMessage(nil) != "" {
		t.Fatal("OccupiedMessage(nil) != empty")
	}
}
