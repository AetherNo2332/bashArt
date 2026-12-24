//go:build pg_live

package store

// PostgreSQL live proof for skills user state: migration 00083 drops the
// never-written agent_mode column and the library category assignment
// (insert without an existing state row, flag preservation, owner check,
// clearing and category deletion) behaves the same as the SQLite proof.
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_slice1_test?sslmode=disable \
//	  go test -tags pg_live ./capability/skills/store -run '^TestPG_Live_SkillsLibraryCategory$' -count=1 -v

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/capability/skills/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

func TestPG_Live_SkillsLibraryCategory(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations on postgres: %v", err)
	}

	// 00083 dropped agent_mode; library_category_id remains.
	rows, err := db.QueryContext(ctx, `SELECT column_name FROM information_schema.columns WHERE table_name = 'user_skill_states'`)
	if err != nil {
		t.Fatalf("query columns: %v", err)
	}
	cols := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan column: %v", err)
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("columns rows: %v", err)
	}
	_ = rows.Close()
	if cols["agent_mode"] || !cols["library_category_id"] {
		t.Fatalf("user_skill_states columns = %v, want no agent_mode and library_category_id present", cols)
	}

	handle, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	s, err := New(Deps{DB: handle})
	if err != nil {
		t.Fatalf("skills store: %v", err)
	}
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	skill := api.SkillSummary{
		ID: "pg-skill-1", Slug: "pg-skill-1", OwnerUserID: "pg-user-1", Scope: api.SkillScopeUser,
		Name: "PG Skill", Summary: "pg", Status: api.StatusDraft, Tags: []string{},
		CurrentVersionID: "pg-ver-1", VersionLabel: "v1", Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	if _, err := s.CreateSkill(ctx, skill,
		api.SkillVersion{ID: "pg-ver-1", SkillID: skill.ID, VersionLabel: "v1", CreatedBy: "pg-user-1", CreatedAt: now},
		[]api.SkillPackageFile{{
			ID: "pg-file-1", SkillID: skill.ID, VersionID: "pg-ver-1", Path: "SKILL.md",
			Content: "# PG", MimeType: "text/markdown; charset=utf-8", SizeBytes: 4, CreatedAt: now, UpdatedAt: now,
		}}, nil); err != nil {
		t.Fatalf("create skill on postgres: %v", err)
	}
	cat, err := s.CreateCategory(ctx, api.SkillLibraryCategory{ID: "pg-cat-1", UserID: "pg-user-1", Name: "Scripts", CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatalf("create category on postgres: %v", err)
	}
	foreign, err := s.CreateCategory(ctx, api.SkillLibraryCategory{ID: "pg-cat-2", UserID: "pg-user-2", Name: "Foreign", CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatalf("create foreign category on postgres: %v", err)
	}

	// No state row yet: upsert with favorite/added false.
	state, err := s.AssignLibraryCategory(ctx, "pg-user-1", skill.ID, cat.ID, now.Add(time.Minute))
	if err != nil || state.LibraryCategoryID != cat.ID || state.IsFavorite || state.IsAdded {
		t.Fatalf("insert category state = %+v err=%v", state, err)
	}
	detail, ok, err := s.GetSkill(ctx, skill.ID, "pg-user-1")
	if err != nil || !ok || detail.LibraryCategoryID != cat.ID {
		t.Fatalf("get skill on postgres = %+v ok=%v err=%v", detail, ok, err)
	}

	// Existing favorite/added flags survive; foreign category is rejected.
	yes := true
	if _, err := s.UpsertUserState(ctx, "pg-user-1", skill.ID, &yes, &yes, now); err != nil {
		t.Fatalf("upsert flags on postgres: %v", err)
	}
	state, err = s.AssignLibraryCategory(ctx, "pg-user-1", skill.ID, cat.ID, now.Add(2*time.Minute))
	if err != nil || !state.IsFavorite || !state.IsAdded || state.LibraryCategoryID != cat.ID {
		t.Fatalf("state after update = %+v err=%v", state, err)
	}
	if _, err := s.AssignLibraryCategory(ctx, "pg-user-1", skill.ID, foreign.ID, now); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("foreign category err = %v, want ErrInvalidRequest", err)
	}
	cleared, err := s.AssignLibraryCategory(ctx, "pg-user-1", skill.ID, "", now.Add(3*time.Minute))
	if err != nil || cleared.LibraryCategoryID != "" || !cleared.IsFavorite || !cleared.IsAdded {
		t.Fatalf("cleared state = %+v err=%v", cleared, err)
	}

	// Deleting the category clears the stored assignment.
	if _, err := s.AssignLibraryCategory(ctx, "pg-user-1", skill.ID, cat.ID, now.Add(4*time.Minute)); err != nil {
		t.Fatalf("reassign category: %v", err)
	}
	if err := s.DeleteCategory(ctx, "pg-user-1", cat.ID); err != nil {
		t.Fatalf("delete category on postgres: %v", err)
	}
	detail, _, err = s.GetSkill(ctx, skill.ID, "pg-user-1")
	if err != nil || detail.LibraryCategoryID != "" {
		t.Fatalf("library category after delete = %q err=%v", detail.LibraryCategoryID, err)
	}

	// Deterministic PG row-lock proof: hold the category row with FOR UPDATE
	// (what DeleteCategory's DELETE would take), start AssignLibraryCategory,
	// then commit the category deletion while the assigner is waiting. With
	// LockRow the assigner blocks, wakes up after the commit and rejects the
	// now-missing category as ErrInvalidRequest; without it the assigner would
	// finish immediately and could leave a dangling library_category_id.
	locked, err := s.CreateCategory(ctx, api.SkillLibraryCategory{ID: "pg-cat-lock", UserID: "pg-user-1", Name: "Locked", CreatedAt: now, UpdatedAt: now})
	if err != nil {
		t.Fatalf("create lock category: %v", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin lock tx: %v", err)
	}
	var lockedID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM skill_library_categories WHERE id = $1 FOR UPDATE`, locked.ID).Scan(&lockedID); err != nil {
		_ = tx.Rollback()
		t.Fatalf("lock category row: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, assignErr := s.AssignLibraryCategory(ctx, "pg-user-1", skill.ID, locked.ID, now.Add(5*time.Minute))
		done <- assignErr
	}()
	select {
	case early := <-done:
		_ = tx.Rollback()
		t.Fatalf("AssignLibraryCategory passed a FOR UPDATE lock without waiting: %v", early)
	case <-time.After(300 * time.Millisecond):
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM skill_library_categories WHERE id = $1`, locked.ID); err != nil {
		_ = tx.Rollback()
		t.Fatalf("delete locked category: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit category delete: %v", err)
	}
	select {
	case assignErr := <-done:
		if !errors.Is(assignErr, api.ErrInvalidRequest) {
			t.Fatalf("assign after concurrent category delete err = %v, want ErrInvalidRequest", assignErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("AssignLibraryCategory did not finish after the category lock was released")
	}
	var dangling int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM user_skill_states u WHERE u.library_category_id <> '' AND NOT EXISTS (SELECT 1 FROM skill_library_categories c WHERE c.id = u.library_category_id)`,
	).Scan(&dangling); err != nil || dangling != 0 {
		t.Fatalf("dangling library_category_id rows = %d err=%v, want 0", dangling, err)
	}
}
