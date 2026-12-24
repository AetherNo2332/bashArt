package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

// redeemTableColumns lists the real column names of one SQLite table.
func redeemTableColumns(t *testing.T, s *S, table string) map[string]bool {
	t.Helper()
	rows, err := s.db.Query(context.Background(), s.sql("PRAGMA table_info("+table+")"))
	if err != nil {
		t.Fatalf("table_info %s: %v", table, err)
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var (
			cid        int
			name       string
			ctype      string
			notNull    int
			defaultV   any
			primaryKey int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &defaultV, &primaryKey); err != nil {
			t.Fatalf("scan table_info %s: %v", table, err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("table_info %s rows: %v", table, err)
	}
	return columns
}

// TestSQLite_RedeemCodesStoreOnlyHashAndSuffix is the real-database proof for
// D-BILL-02: the plaintext column is gone from the migrated schema, the batch
// write stores only the hash/suffix and a hash-derived row id, and neither the
// stored rows nor any administrator projection contains the full code.
func TestSQLite_RedeemCodesStoreOnlyHashAndSuffix(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	c1 := "00000000000000000000000000000001"
	c2 := "00000000000000000000000000000002"

	codeColumns := redeemTableColumns(t, s, "redeem_codes")
	if codeColumns["code"] {
		t.Fatal("redeem_codes still has a plaintext code column")
	}
	if !codeColumns["code_hash"] || !codeColumns["code_suffix"] {
		t.Fatalf("redeem_codes columns = %v, want code_hash and code_suffix", codeColumns)
	}
	var indexSQL string
	if err := db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'index' AND name = 'idx_redeem_codes_code_hash'`).Scan(&indexSQL); err != nil {
		t.Fatalf("lookup code_hash index: %v", err)
	}
	if !strings.Contains(indexSQL, "UNIQUE") || !strings.Contains(indexSQL, "code_hash <> ''") {
		t.Fatalf("code_hash index = %q, want a partial unique index", indexSQL)
	}
	var oldIndexCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_redeem_codes_code'`).Scan(&oldIndexCount); err != nil {
		t.Fatalf("lookup old index: %v", err)
	}
	if oldIndexCount != 0 {
		t.Fatal("the plaintext code unique index still exists")
	}

	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if err := s.PublishBatch(ctx, api.RedeemBatch{
		ID: "b1", CreatedBy: "admin", Count: 2, Microcredits: bigOf(50),
		Note: "promo", CreatedAt: at, Codes: []string{c1, c2},
	}); err != nil {
		t.Fatalf("publish: %v", err)
	}

	var (
		id, batchID, hash, suffix string
		amount                    int64
		redeemedBy, redeemedAt    string
	)
	if err := db.QueryRowContext(ctx,
		`SELECT id, batch_id, code_hash, code_suffix, amount_microcredits, redeemed_by, COALESCE(redeemed_at, '')
		 FROM redeem_codes WHERE code_hash = ?`, redeemCodeHash(c1)).Scan(&id, &batchID, &hash, &suffix, &amount, &redeemedBy, &redeemedAt); err != nil {
		t.Fatalf("read stored c1: %v", err)
	}
	if hash != redeemCodeHash(c1) || suffix != redeemCodeSuffix(c1) || batchID != "b1" || amount != 50 || redeemedBy != "" || redeemedAt != "" {
		t.Fatalf("stored c1 = id %q batch %q hash %q suffix %q amount %d redeemedBy %q redeemedAt %q", id, batchID, hash, suffix, amount, redeemedBy, redeemedAt)
	}
	if id != "b1-"+hash[:16] {
		t.Fatalf("row id = %q, want hash-derived id %q", id, "b1-"+hash[:16])
	}
	if strings.Contains(id, c1) || len(c1) == len(suffix) {
		t.Fatalf("row id/suffix leaked the full code: id=%q suffix=%q", id, suffix)
	}
	if len(suffix) != 6 || !strings.HasSuffix(c1, suffix) {
		t.Fatalf("suffix = %q, want the last 6 characters of c1", suffix)
	}

	// No column of any stored row carries the plaintext value.
	dump := textValue(t, db,
		`SELECT COALESCE(id,'') || '|' || COALESCE(batch_id,'') || '|' || COALESCE(code_hash,'') || '|' || COALESCE(code_suffix,'') || '|' ||
		        COALESCE(redeemed_by,'') || '|' || COALESCE(redeemed_at,'') || '|' || COALESCE(created_at,'') || '|' ||
		        COALESCE(disabled_at,'') || '|' || COALESCE(disabled_by,'')
		 FROM redeem_codes WHERE code_hash = ?`, redeemCodeHash(c1))
	if strings.Contains(dump, c1) || strings.Contains(dump, c2) {
		t.Fatalf("a stored redeem row contains a plaintext code: %q", dump)
	}

	// A plaintext lookup can no longer resolve a row: only the hash column exists.
	if _, err := db.ExecContext(ctx, `SELECT code FROM redeem_codes WHERE code = ?`, c1); err == nil {
		t.Fatal("the removed plaintext column is still queryable")
	}

	// Duplicate plaintext codes collide on code_hash and roll the whole batch back.
	if err := s.PublishBatch(ctx, api.RedeemBatch{
		ID: "b-dup", CreatedBy: "admin", Count: 1, Microcredits: bigOf(50), CreatedAt: at, Codes: []string{c1},
	}); err == nil {
		t.Fatal("a duplicate plaintext code was accepted through its hash")
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM redeem_batches WHERE id = 'b-dup'`); rows != 0 {
		t.Fatalf("failed duplicate batch left its header behind: %d rows", rows)
	}

	// Admin projections expose only the suffix and the derived row id.
	codes, total, err := s.ListRedeemCodes(ctx, "b1", api.RedeemCodeQuery{}, 10, 0)
	if err != nil || total != 2 || len(codes) != 2 {
		t.Fatalf("list codes = %d/%d err %v", len(codes), total, err)
	}
	for _, code := range codes {
		if code.CodeSuffix == c1 || code.CodeSuffix == c2 || !strings.Contains(c1+c2, code.CodeSuffix) {
			t.Fatalf("admin list code suffix = %q, want a 6-character tail only", code.CodeSuffix)
		}
		if len(code.CodeSuffix) != 6 {
			t.Fatalf("admin list code suffix length = %d, want 6", len(code.CodeSuffix))
		}
	}
	detail, err := s.GetRedeemCode(ctx, id)
	if err != nil {
		t.Fatalf("get code: %v", err)
	}
	if detail.ID != id || detail.CodeSuffix != redeemCodeSuffix(c1) || detail.BatchID != "b1" {
		t.Fatalf("code detail = %+v", detail)
	}

	// Claiming matches by hash only; the plaintext passed to the store is hashed
	// before the lookup and is not echoed in the result.
	claimAt := at.Add(time.Minute)
	claim, err := s.ClaimCode(ctx, c1, "u1", claimAt)
	if err != nil {
		t.Fatalf("claim by hash: %v", err)
	}
	if claim.AmountMicrocredits.Int64() != 50 || claim.CodeHash != redeemCodeHash(c1) || claim.CodeSuffix != redeemCodeSuffix(c1) {
		t.Fatalf("claim = %+v", claim)
	}
	if strings.Contains(claim.CodeHash, c1) || strings.Contains(claim.CodeSuffix, c1) {
		t.Fatalf("claim leaked the plaintext code: %+v", claim)
	}
	if redeemedBy := textValue(t, db, `SELECT redeemed_by FROM redeem_codes WHERE code_hash = ?`, redeemCodeHash(c1)); redeemedBy != "u1" {
		t.Fatalf("redeemed_by after claim = %q, want u1", redeemedBy)
	}
	if _, err := s.ClaimCode(ctx, c1, "u2", claimAt); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("second claim = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.ClaimCode(ctx, "ffffffffffffffffffffffffffffffff", "u1", claimAt); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unknown code = %v, want ErrNotFound", err)
	}
	if _, err := s.GetRedeemCode(ctx, "missing-code-id"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unknown code id = %v, want ErrNotFound", err)
	}
}

// TestSQLite_RedeemCodeExpiryEnforcedAtClaim is the real-database proof for
// D-BILL-01: the batch expiry is persisted and projected, an expired batch is
// refused with ErrRedeemCodeExpired by the atomic claim (leaving the balance
// side untouched), a future batch claims normally, and no expiry stays
// claimable forever.
func TestSQLite_RedeemCodeExpiryEnforcedAtClaim(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	expiry := base.Add(time.Hour)

	code := func(n byte) string {
		return "0000000000000000000000000000000" + string([]byte{'0' + n})
	}
	cExpired := code(1)
	cExpiredOk := code(2)
	cFuture := code(3)
	cForever := code(4)
	publish := func(batchID string, expiresAt time.Time, codes ...string) {
		t.Helper()
		if err := s.PublishBatch(ctx, api.RedeemBatch{
			ID: batchID, CreatedBy: "admin", Count: len(codes), Microcredits: bigOf(25),
			Note: batchID, CreatedAt: base, ExpiresAt: expiresAt, Codes: codes,
		}); err != nil {
			t.Fatalf("publish %s: %v", batchID, err)
		}
	}
	publish("b-expired", expiry, cExpired, cExpiredOk)
	publish("b-future", base.Add(2*time.Hour), cFuture)
	publish("b-forever", time.Time{}, cForever)

	batches, total, err := s.ListRedeemBatches(ctx, api.RedeemBatchQuery{}, 10, 0)
	if err != nil || total != 3 || len(batches) != 3 {
		t.Fatalf("list batches = %d/%d err %v", len(batches), total, err)
	}
	byID := map[string]api.RedeemBatch{}
	for _, batch := range batches {
		byID[batch.ID] = batch
	}
	if !byID["b-expired"].ExpiresAt.Equal(expiry) || !byID["b-future"].ExpiresAt.Equal(base.Add(2*time.Hour)) || !byID["b-forever"].ExpiresAt.IsZero() {
		t.Fatalf("batch expiries = expired %v future %v forever %v", byID["b-expired"].ExpiresAt, byID["b-future"].ExpiresAt, byID["b-forever"].ExpiresAt)
	}
	// Every code projection carries the owning batch's effective expiry.
	for batchID, want := range map[string]time.Time{"b-expired": expiry, "b-future": base.Add(2 * time.Hour), "b-forever": time.Time{}} {
		codes, _, err := s.ListRedeemCodes(ctx, batchID, api.RedeemCodeQuery{}, 10, 0)
		if err != nil || len(codes) == 0 {
			t.Fatalf("codes of %s = %v err %v", batchID, codes, err)
		}
		for _, item := range codes {
			if !item.ExpiresAt.Equal(want) {
				t.Fatalf("%s code ExpiresAt = %v, want %v", batchID, item.ExpiresAt, want)
			}
		}
	}
	expiredDetail, err := s.GetRedeemCode(ctx, "b-expired-"+redeemCodeHash(cExpired)[:16])
	if err != nil || !expiredDetail.ExpiresAt.Equal(expiry) || expiredDetail.Status != api.RedeemCodeUnredeemed {
		t.Fatalf("expired code detail = %+v err %v", expiredDetail, err)
	}

	// At the expiry instant and after it the conditional claim matches nothing.
	for name, at := range map[string]time.Time{"at expiry": expiry, "after expiry": expiry.Add(time.Second)} {
		if _, err := s.ClaimCode(ctx, cExpired, "u1", at); !errors.Is(err, api.ErrRedeemCodeExpired) {
			t.Fatalf("%s: claim = %v, want ErrRedeemCodeExpired", name, err)
		}
		if redeemedBy := textValue(t, db, `SELECT redeemed_by FROM redeem_codes WHERE code_hash = ?`, redeemCodeHash(cExpired)); redeemedBy != "" {
			t.Fatalf("%s: expired claim wrote redeemed_by=%q", name, redeemedBy)
		}
	}
	// A code from the same batch claimed before the expiry still succeeds.
	if claim, err := s.ClaimCode(ctx, cExpiredOk, "u1", expiry.Add(-time.Second)); err != nil || claim.AmountMicrocredits.Int64() != 25 {
		t.Fatalf("pre-expiry claim = %+v err %v", claim, err)
	}
	// A future-expiry batch claims normally before its expiry.
	if claim, err := s.ClaimCode(ctx, cFuture, "u1", base.Add(time.Hour+30*time.Minute)); err != nil || claim.AmountMicrocredits.Int64() != 25 {
		t.Fatalf("future batch claim = %+v err %v", claim, err)
	}
	// A batch with NULL expires_at stays claimable far into the future.
	if claim, err := s.ClaimCode(ctx, cForever, "u1", base.Add(1000*time.Hour)); err != nil || claim.AmountMicrocredits.Int64() != 25 {
		t.Fatalf("no-expiry claim = %+v err %v", claim, err)
	}

	// The expired batch's claimed count reflects only the valid claim, and its
	// expired code can still be disabled by an administrator.
	batches, _, err = s.ListRedeemBatches(ctx, api.RedeemBatchQuery{}, 10, 0)
	if err != nil {
		t.Fatalf("list batches after claims: %v", err)
	}
	for _, batch := range batches {
		if batch.ID == "b-expired" && batch.RedeemedCount != 1 {
			t.Fatalf("expired batch redeemed count = %d, want 1", batch.RedeemedCount)
		}
	}
	if _, err := s.DisableCodeThen(ctx, "b-expired-"+redeemCodeHash(cExpired)[:16], "admin", "expired cleanup", base.Add(2*time.Hour), nil); err != nil {
		t.Fatalf("disable expired unredeemed code: %v", err)
	}
}
