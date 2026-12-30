package migrations

import (
	"context"
	"strings"
	"testing"
)

// TestFeedbackMigration_UserFeedbackSchema runs the full migration set twice on
// a real SQLite database. 00080 and its 00081 follow-up must be embedded,
// user_feedback must exist with the self-owned columns and defaults (including
// the user-visible reply / replied_at pair), the kind/status CHECK vocabularies
// must be enforced, and the three list-shape indexes must be present exactly
// once in the ledger.
func TestFeedbackMigration_UserFeedbackSchema(t *testing.T) {
	ctx := context.Background()

	embedded := map[string]bool{}
	for _, migration := range mustAll(t) {
		if migration.Name == "feedback" {
			embedded[migration.Version] = true
		}
	}
	for _, version := range []string{"00080", "00081", "00083"} {
		if !embedded[version] {
			t.Fatalf("%s_feedback.sql is not embedded", version)
		}
	}

	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}

	cols := billingRedeemColumns(t, ctx, db, "user_feedback")
	for _, want := range []string{
		"id", "user_id", "user_name", "user_email", "title", "content", "contact", "kind", "status", "admin_note",
		"handled_by", "handled_at", "attachment_resource_ids", "created_at", "updated_at",
		"reply", "replied_at",
	} {
		if !cols[want] {
			t.Fatalf("user_feedback columns = %v, want %q", cols, want)
		}
	}

	// Defaults: an omitted row takes kind=other, status=pending, empty note, an
	// empty attachment array and no reply at all.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO user_feedback (id, user_id, title, created_at, updated_at)
		 VALUES ('fb-defaults', 'u1', '标题', '2026-12-23T00:00:00Z', '2026-12-23T00:00:00Z')`); err != nil {
		t.Fatalf("insert row with defaults: %v", err)
	}
	var kind, status, note, handledBy, attachments, reply string
	var handledAt, repliedAt any
	if err := db.QueryRowContext(ctx,
		`SELECT kind, status, admin_note, handled_by, attachment_resource_ids, handled_at, reply, replied_at
		 FROM user_feedback WHERE id = 'fb-defaults'`).
		Scan(&kind, &status, &note, &handledBy, &attachments, &handledAt, &reply, &repliedAt); err != nil {
		t.Fatalf("read defaults: %v", err)
	}
	if kind != "other" || status != "pending" || note != "" || handledBy != "" || attachments != "[]" {
		t.Fatalf("defaults = kind %q status %q note %q handled_by %q attachments %q, want other/pending/''/''/[]",
			kind, status, note, handledBy, attachments)
	}
	if handledAt != nil {
		t.Fatalf("handled_at default = %v, want NULL", handledAt)
	}
	if reply != "" {
		t.Fatalf("reply default = %q, want an empty string (no reply yet)", reply)
	}
	if repliedAt != nil {
		t.Fatalf("replied_at default = %v, want NULL", repliedAt)
	}

	// The snapshot and contact columns default to an empty string: a pre-existing
	// row carries no identity snapshot and no reachability note.
	var userName, userEmail, contact string
	if err := db.QueryRowContext(ctx,
		`SELECT user_name, user_email, contact FROM user_feedback WHERE id = 'fb-defaults'`).
		Scan(&userName, &userEmail, &contact); err != nil {
		t.Fatalf("read snapshot defaults: %v", err)
	}
	if userName != "" || userEmail != "" || contact != "" {
		t.Fatalf("snapshot/contact defaults = %q/%q/%q, want all empty", userName, userEmail, contact)
	}

	// The reply pair is writable independently of the internal note: an
	// administrator answer never has to fill admin_note, and vice versa.
	if _, err := db.ExecContext(ctx,
		`UPDATE user_feedback SET reply = '已在下一版修复', replied_at = '2026-12-23T01:00:00Z'
		 WHERE id = 'fb-defaults'`); err != nil {
		t.Fatalf("write reply: %v", err)
	}
	var storedNote, storedReply string
	var storedRepliedAt any
	if err := db.QueryRowContext(ctx,
		`SELECT admin_note, reply, replied_at FROM user_feedback WHERE id = 'fb-defaults'`).
		Scan(&storedNote, &storedReply, &storedRepliedAt); err != nil {
		t.Fatalf("read reply: %v", err)
	}
	if storedNote != "" || storedReply != "已在下一版修复" || storedRepliedAt != "2026-12-23T01:00:00Z" {
		t.Fatalf("note=%q reply=%q replied_at=%v, want ''/'已在下一版修复'/'2026-12-23T01:00:00Z'",
			storedNote, storedReply, storedRepliedAt)
	}

	// CHECK vocabularies reject a value outside the module's own vocabulary.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO user_feedback (id, user_id, title, kind, created_at, updated_at)
		 VALUES ('fb-bad-kind', 'u1', 't', 'complaint', 'now', 'now')`); err == nil {
		t.Fatal("CHECK kind vocabulary was not enforced")
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO user_feedback (id, user_id, title, status, created_at, updated_at)
		 VALUES ('fb-bad-status', 'u1', 't', 'done', 'now', 'now')`); err == nil {
		t.Fatal("CHECK status vocabulary was not enforced")
	}

	// Indexes: the caller page, the admin status filter and the admin kind
	// filter each have their own list-shape index.
	for name, wantColumn := range map[string]string{
		"idx_user_feedback_user_created":   "user_id",
		"idx_user_feedback_status_created": "status",
		"idx_user_feedback_kind_created":   "kind",
	} {
		stmt := billingIndexSQL(t, ctx, db, name)
		if stmt == "" || !strings.Contains(stmt, wantColumn) || !strings.Contains(stmt, "created_at") {
			t.Fatalf("index %q = %q, want (%s, created_at)", name, stmt, wantColumn)
		}
	}

	// Ledger: 00080 and its 00081 follow-up are recorded exactly once after the
	// double apply.
	for _, version := range []string{"00080", "00081", "00083"} {
		var ledgerRows int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).
			Scan(&ledgerRows); err != nil || ledgerRows != 1 {
			t.Fatalf("%s ledger rows = %d err %v, want 1", version, ledgerRows, err)
		}
	}
}
