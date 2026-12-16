package store

// Real-SQLite proof of the delete audit hook: the resource row, the usage
// reclaim and the audit INSERT are one transaction. A SQLite trigger on
// admin_audit_events makes that INSERT fail, and the row plus its used_bytes
// must survive unchanged.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

const deleteAuditInsertSQL = `INSERT INTO admin_audit_events
	(id, actor_user_id, action, target_type, target_id, summary, metadata_json, created_at, reason, request_id, trace_id)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

type deleteAuditSink struct {
	mu      sync.Mutex
	entries []auditmodel.Entry
	seq     int
}

func (a *deleteAuditSink) AppendTx(ctx context.Context, txn tx.Tx, entry auditmodel.Entry) error {
	if txn == nil {
		return errors.New("deleteAuditSink: nil transaction")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.seq++
	id := entry.ID
	if id == "" {
		id = fmt.Sprintf("audit-%04d", a.seq)
	}
	metadata := "{}"
	if entry.Metadata != nil {
		encoded, err := json.Marshal(entry.Metadata)
		if err != nil {
			return err
		}
		metadata = string(encoded)
	}
	created := entry.CreatedAt.UTC()
	if created.IsZero() {
		created = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	}
	if _, err := txn.Exec(ctx, deleteAuditInsertSQL,
		id, entry.ActorUserID, entry.Action, entry.TargetType, entry.TargetID,
		entry.Summary, metadata, created.Format("2006-01-02T15:04:05.000000000Z07:00"),
		entry.Reason, entry.RequestID, entry.TraceID); err != nil {
		return err
	}
	a.entries = append(a.entries, entry)
	return nil
}

func (a *deleteAuditSink) Entries() []auditmodel.Entry {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]auditmodel.Entry, len(a.entries))
	copy(out, a.entries)
	return out
}

func seedDeletableResource(t *testing.T, s *S, id string, storedBytes int64) {
	t.Helper()
	ctx := context.Background()
	at := sqliteBaseTime()
	resource := api.Resource{
		ID: id, UserID: "usr-1", Kind: "video", ObjectKey: "objects/usr-1/" + id + ".mp4",
		StoredBytes: storedBytes, IngestMode: "direct", PlaybackStatus: "ready",
		UploadKey: "upload-" + id, CreatedAt: at,
	}
	if err := s.InsertResource(ctx, resource); err != nil {
		t.Fatalf("insert resource: %v", err)
	}
	if _, err := s.CommitUsage(ctx, "usr-1", storedBytes, at); err != nil {
		t.Fatalf("commit usage: %v", err)
	}
}

func deleteAuditCallback(sink *deleteAuditSink, actor, resourceID string, storedBytes int64) func(tx.Tx) error {
	entry := auditmodel.Entry{
		ActorUserID: actor,
		Action:      "assets.resource_delete",
		TargetType:  "asset_resource",
		TargetID:    resourceID,
		Summary:     "delete resource " + resourceID,
		RequestID:   "req-" + resourceID,
		TraceID:     "req-" + resourceID,
		Metadata: map[string]string{
			"resource_id": resourceID,
			"size_bytes":  fmt.Sprintf("%d", storedBytes),
		},
	}
	return func(txn tx.Tx) error { return sink.AppendTx(context.Background(), txn, entry) }
}

// TestDeleteResourceRowThen_AuditFailureKeepsResourceAndUsage: a failing audit
// INSERT rolls the row delete and the used_bytes reclaim back; dropping the
// trigger lets the same delete commit both the row and the audit row.
func TestDeleteResourceRowThen_AuditFailureKeepsResourceAndUsage(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t, SQLite)
	seedDeletableResource(t, s, "res-1", 1000)
	sink := &deleteAuditSink{}

	if _, err := s.db.Exec(ctx, `CREATE TRIGGER audit_fail BEFORE INSERT ON admin_audit_events
		BEGIN SELECT RAISE(ABORT, 'audit-fail'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	err := s.DeleteResourceRowThen(ctx, "res-1", deleteAuditCallback(sink, "usr-1", "res-1", 1000))
	if err == nil {
		t.Fatal("delete succeeded although its audit INSERT failed")
	}
	if _, err := s.Resource(ctx, "usr-1", "res-1"); err != nil {
		t.Fatalf("resource row vanished with the failed audit: %v", err)
	}
	if used := rawInt(t, s, `SELECT used_bytes FROM user_storage_states WHERE user_id = ?`, "usr-1"); used != 1000 {
		t.Fatalf("used_bytes after rollback = %d, want 1000", used)
	}
	if got := rawInt(t, s, `SELECT COUNT(*) FROM admin_audit_events`); got != 0 {
		t.Fatalf("audit rows after trigger failure = %d, want 0", got)
	}

	if _, err := s.db.Exec(ctx, `DROP TRIGGER audit_fail`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	if err := s.DeleteResourceRowThen(ctx, "res-1", deleteAuditCallback(sink, "usr-1", "res-1", 1000)); err != nil {
		t.Fatalf("delete after trigger dropped: %v", err)
	}
	if _, err := s.Resource(ctx, "usr-1", "res-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("resource after successful delete = %v, want ErrNotFound", err)
	}
	if used := rawInt(t, s, `SELECT used_bytes FROM user_storage_states WHERE user_id = ?`, "usr-1"); used != 0 {
		t.Fatalf("used_bytes after successful delete = %d, want 0", used)
	}
	if got := rawInt(t, s, `SELECT COUNT(*) FROM admin_audit_events`); got != 1 {
		t.Fatalf("audit rows after success = %d, want 1", got)
	}
	if entries := sink.Entries(); len(entries) != 1 || entries[0].TargetID != "res-1" {
		t.Fatalf("recorded audit entries = %+v", entries)
	}
}

// TestDeleteResourceRowThen_MissingRowNeverCallsAudit: a retried delete whose row
// is already gone is a no-op and must not call the governance callback.
func TestDeleteResourceRowThen_MissingRowNeverCallsAudit(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t, SQLite)
	called := false
	if err := s.DeleteResourceRowThen(ctx, "res-missing", func(tx.Tx) error {
		called = true
		return nil
	}); err != nil {
		t.Fatalf("missing-row delete: %v", err)
	}
	if called {
		t.Fatal("audit callback ran for a missing resource row")
	}
	if got := rawInt(t, s, `SELECT COUNT(*) FROM admin_audit_events`); got != 0 {
		t.Fatalf("audit rows = %d, want 0", got)
	}
}

// TestDeleteResourceRowThen_ConcurrentWinnerOwnsTheAudit: two deleters race for
// the same row; only the one whose DELETE affected a row runs its callback, so
// exactly one audit row is written.
func TestDeleteResourceRowThen_ConcurrentWinnerOwnsTheAudit(t *testing.T) {
	ctx := context.Background()
	s := openSQLiteStore(t, SQLite)
	seedDeletableResource(t, s, "res-1", 500)
	sink := &deleteAuditSink{}

	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func(worker int) {
			defer wg.Done()
			errs[worker] = s.DeleteResourceRowThen(ctx, "res-1", deleteAuditCallback(sink, "usr-1", "res-1", 500))
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("deleter %d: %v", i, err)
		}
	}
	// Both callbacks may run only if both deletes reported a row removed; the
	// store serializes the two transactions so the second finds no row. Thus
	// exactly one audit entry is expected.
	if got := len(sink.Entries()); got != 1 {
		t.Fatalf("audit entries = %d, want exactly 1 for one physically deleted row", got)
	}
	if got := rawInt(t, s, `SELECT COUNT(*) FROM admin_audit_events`); got != 1 {
		t.Fatalf("audit rows = %d, want 1", got)
	}
}
