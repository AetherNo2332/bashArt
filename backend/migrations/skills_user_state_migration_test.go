package migrations

import (
	"context"
	"testing"
)

// TestSkillsUserStateMigration_DropsAgentModeKeepsLibraryCategory applies the
// full migration set twice on a real SQLite database: migration 00083 drops the
// never-written agent_mode column while library_category_id and the state
// columns stay usable, and the ledger records 00083 exactly once.
func TestSkillsUserStateMigration_DropsAgentModeKeepsLibraryCategory(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}

	cols := billingRedeemColumns(t, ctx, db, "user_skill_states")
	for _, want := range []string{"user_id", "skill_id", "is_favorite", "is_added", "library_category_id", "updated_at"} {
		if !cols[want] {
			t.Fatalf("user_skill_states columns = %v, want %q", cols, want)
		}
	}
	if cols["agent_mode"] {
		t.Fatal("user_skill_states.agent_mode was not dropped by migration 00083")
	}

	if _, err := db.ExecContext(ctx,
		`INSERT INTO user_skill_states (user_id, skill_id, is_favorite, is_added, library_category_id, updated_at)
		 VALUES ('u1', 's1', 1, 1, 'cat-1', '2026-12-24T00:00:00Z')`); err != nil {
		t.Fatalf("insert user_skill_states after drop: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`UPDATE user_skill_states SET library_category_id = '' WHERE user_id = 'u1' AND skill_id = 's1'`); err != nil {
		t.Fatalf("clear library category after drop: %v", err)
	}

	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00083'`).Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00083 ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}
