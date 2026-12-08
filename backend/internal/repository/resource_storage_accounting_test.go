package repository

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
)

func TestUserStoredFileBytesChargesOriginalsOncePerOwner(t *testing.T) {
	db, repo, _ := uploadReservationTestDB(t)
	rows := []model.Resource{
		{ID: "original", UserID: "user", Provider: "local", ObjectKey: "file", Size: 200, StoredBytes: 20, IngestMode: model.ResourceIngestModeStore},
		{ID: "alias", UserID: "user", ObjectKey: "file", Size: 180, StoredBytes: 30, IngestMode: model.ResourceIngestModeStore},
		{ID: "mirror", UserID: "user", Provider: "s3", ObjectKey: "file", Size: 300, StoredBytes: 40, IngestMode: model.ResourceIngestModeDirectMirror},
		{ID: "direct", UserID: "user", Provider: "local", ObjectKey: "file", Size: 500, StoredBytes: 500, IngestMode: model.ResourceIngestModeDirect},
		{ID: "explicit-zero", UserID: "user", ObjectKey: "no-charge", Size: 500, IngestMode: model.ResourceIngestModeStore},
		{ID: "no-object", UserID: "user", Size: 500, StoredBytes: 500, IngestMode: model.ResourceIngestModeStore},
		{ID: "legacy", UserID: "user", Size: 10},
		{ID: "other-owner", UserID: "other", Provider: "local", ObjectKey: "file", Size: 600, StoredBytes: 60, IngestMode: model.ResourceIngestModeStore},
		{ID: "failed", UserID: "user", ObjectKey: "failed", Size: 600, StoredBytes: 600, IngestMode: model.ResourceIngestModeStore, Status: model.ResourceStatusFailed},
	}
	for i := range rows {
		if rows[i].Status == "" {
			rows[i].Status = model.ResourceStatusReady
		}
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	assertResourceStorageUsage(t, repo, "user", 80)
	assertResourceStorageUsage(t, repo, "other", 60)
}

func TestResourceStorageAccountingOnCreateSaveAndCleanup(t *testing.T) {
	_, repo, _ := uploadReservationTestDB(t)
	now := time.Now()
	record := model.Resource{
		ID: "upload", UserID: "user", ObjectKey: "original.png", Provider: "local", Size: 40,
		Status: model.ResourceStatusPending, CreatedAt: now.Add(-2 * time.Hour), UpdatedAt: now.Add(-2 * time.Hour),
	}
	if err := repo.CreateResource(&record); err != nil {
		t.Fatal(err)
	}
	assertPersistedResourceStorage(t, repo, record.ID, model.ResourceIngestModeStore, 0)
	assertResourceStorageUsage(t, repo, "user", 0)
	assertStaleResourceCandidate(t, repo, now, record.ID, model.ResourceStatusPending, record.ObjectKey)

	record.Status = model.ResourceStatusReady
	if err := repo.SaveResource(&record); err != nil {
		t.Fatal(err)
	}
	assertPersistedResourceStorage(t, repo, record.ID, model.ResourceIngestModeStore, 40)
	record.Size = 50
	record.PlaybackObjectKey = "proxy.mp4"
	record.ThumbnailSize = 10
	if err := repo.SaveResource(&record); err != nil {
		t.Fatal(err)
	}
	assertPersistedResourceStorage(t, repo, record.ID, model.ResourceIngestModeStore, 40)
	assertResourceStorageUsage(t, repo, "user", 40)

	record.Status = model.ResourceStatusFailed
	if err := repo.SaveResource(&record); err != nil {
		t.Fatal(err)
	}
	assertPersistedResourceStorage(t, repo, record.ID, model.ResourceIngestModeStore, 0)
	assertStaleResourceCandidate(t, repo, time.Now().Add(2*time.Hour), record.ID, model.ResourceStatusFailed, record.ObjectKey)
}

func TestResourceStorageAccountingAtUploadCommit(t *testing.T) {
	_, repo, peer := uploadReservationTestDB(t)
	const userID = "user"
	const limit = 100
	lease := model.UploadReservation{ID: "mirror-lease", UserID: userID, Size: 60, ExpiresAt: time.Now().Add(time.Hour)}
	if err := repo.ReserveUploadSession(&lease, 1000, limit, 10); err != nil {
		t.Fatal(err)
	}
	direct := model.Resource{ID: "direct", UserID: userID, Size: 600, StoredBytes: 600, Status: model.ResourceStatusReady, IngestMode: model.ResourceIngestModeDirect}
	if err := peer.SaveResourceWithinStorageLimit(&direct, limit, 1000, lease.ID); !errors.Is(err, ErrUploadReservationExpired) {
		t.Fatalf("direct commit with storage reservation: %v", err)
	}
	if err := peer.SaveResourceWithinStorageLimit(&direct, 0, 1000, ""); err != nil {
		t.Fatalf("direct commit at capacity: %v", err)
	}
	assertPersistedResourceStorage(t, repo, direct.ID, model.ResourceIngestModeDirect, 0)

	store := model.Resource{ID: "store", UserID: userID, Size: 40, ObjectKey: "store", Status: model.ResourceStatusPending}
	if err := repo.CreateResource(&store); err != nil {
		t.Fatal(err)
	}
	store.Status = model.ResourceStatusReady
	if err := repo.SaveResourceWithinStorageLimit(&store, limit, 1000, ""); !errors.Is(err, ErrUploadStorageLimit) {
		t.Fatalf("commit ignored active reservation: %v", err)
	}
	if got, err := peer.Resource(store.ID); err != nil || got.Status != model.ResourceStatusPending || got.StoredBytes != 0 {
		t.Fatalf("denied commit left resource = %+v, err = %v", got, err)
	}

	mirror := model.Resource{ID: "mirror", UserID: userID, Size: 250, StoredBytes: 60, ObjectKey: "mirror", Status: model.ResourceStatusReady, IngestMode: model.ResourceIngestModeDirectMirror}
	if err := peer.SaveResourceWithinStorageLimit(&mirror, limit, 1000, lease.ID); err != nil {
		t.Fatal(err)
	}
	assertPersistedResourceStorage(t, repo, mirror.ID, model.ResourceIngestModeDirectMirror, 60)
	if err := repo.ReleaseUploadSession(userID, lease.ID); err != nil {
		t.Fatal(err)
	}
	if used, err := repo.DailyUploadBytes(userID, lease.Day); err != nil || used != 60 {
		t.Fatalf("daily charge after consuming reservation = %d, err = %v", used, err)
	}
	assertResourceStorageUsage(t, repo, userID, 60)
}

func TestResourceStorageAccountingMigrationFromV118(t *testing.T) {
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "upgrade.db")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`DELETE FROM schema_migrations WHERE version = 119`,
		`ALTER TABLE resources DROP COLUMN ingest_mode`,
		`ALTER TABLE resources DROP COLUMN stored_bytes`,
		`INSERT INTO resources (id, user_id, status, provider, object_key, size) VALUES
			('local', 'user', 'ready', 'local', 'local.png', 10),
			('legacy-local', 'user', 'ready', NULL, 'old.png', 20),
			('historical-oss', 'user', 'ready', 'qiniu', 'remote.png', 30),
			('unknown', 'user', 'ready', 'unknown', 'remote.png', 40),
			('missing-key', 'user', 'ready', 's3', NULL, 50),
			('failed', 'user', 'failed', 'local', 'partial.png', 60),
			('pending', 'user', 'pending', 'local', 'staged.png', 70)`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	status, err := database.ReadSchemaStatus(db)
	if err != nil || !status.Ready || status.Current != 119 {
		t.Fatalf("schema status = %+v, err = %v", status, err)
	}
	repo := New(db)
	for id, want := range map[string]int64{
		"local": 10, "legacy-local": 20, "historical-oss": 30, "unknown": 0,
		"missing-key": 0, "failed": 0, "pending": 0,
	} {
		assertPersistedResourceStorage(t, repo, id, model.ResourceIngestModeStore, want)
	}
	assertResourceStorageUsage(t, repo, "user", 60)

	// v119 also runs when the columns already exist, as on the baseline path.
	if err := db.Exec(`INSERT INTO resources (id, user_id, status, provider, object_key, size, stored_bytes, ingest_mode) VALUES
		('direct', 'user', 'ready', 'local', 'direct.png', 80, 80, 'direct'),
		('mirror', 'user', 'ready', 's3', 'mirror.png', 90, 15, 'direct+mirror')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`DELETE FROM schema_migrations WHERE version = 119`).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	assertPersistedResourceStorage(t, repo, "direct", model.ResourceIngestModeDirect, 0)
	assertPersistedResourceStorage(t, repo, "mirror", model.ResourceIngestModeDirectMirror, 15)
	assertResourceStorageUsage(t, repo, "user", 75)
}

func assertResourceStorageUsage(t *testing.T, repo *Repository, userID string, want int64) {
	t.Helper()
	if got, err := repo.UserStoredFileBytes(userID); err != nil || got != want {
		t.Fatalf("stored bytes for %s = %d, want %d, err = %v", userID, got, want, err)
	}
}

func assertPersistedResourceStorage(t *testing.T, repo *Repository, id string, mode model.ResourceIngestMode, bytes int64) {
	t.Helper()
	got, err := repo.Resource(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.IngestMode != mode || got.StoredBytes != bytes {
		t.Fatalf("%s ingest mode and stored bytes = %s, %d, want %s, %d", id, got.IngestMode, got.StoredBytes, mode, bytes)
	}
}

func assertStaleResourceCandidate(t *testing.T, repo *Repository, now time.Time, id string, status model.ResourceStatus, objectKey string) {
	t.Helper()
	got, err := repo.ResourceCleanupCandidates(now.Add(-time.Hour), now.Add(-24*time.Hour), 100)
	if err != nil || len(got) != 1 || got[0].ID != id || got[0].Status != status || got[0].ObjectKey != objectKey {
		t.Fatalf("cleanup candidates = %+v, want %s (%s, %s), err = %v", got, id, status, objectKey, err)
	}
}
