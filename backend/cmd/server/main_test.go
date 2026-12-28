package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"bashart/backend/assembly"
	"bashart/backend/cmd/server/infra"
	"bashart/backend/foundation/credential"
	mailmodel "bashart/backend/foundation/mail"
	"bashart/backend/migrations"
)

// baseServerEnv is the complete environment one run() call reads. Every variable
// is set explicitly (including the SMTP block) so a developer's own shell cannot
// change what the startup tests exercise.
func baseServerEnv(dir, dsn string) map[string]string {
	return map[string]string{
		"BASHART_HTTP_ADDR":                  "127.0.0.1:99999", // invalid port: ListenAndServe fails after wiring
		"BASHART_TIMEZONE":                   "Asia/Shanghai",
		"BASHART_DB_DRIVER":                  "sqlite",
		"BASHART_DB_DSN":                     dsn,
		"BASHART_DB_MAX_OPEN":                "",
		"BASHART_REDIS_DRIVER":               "redis",       // pin the driver so a host env cannot switch modes
		"BASHART_REDIS_ADDR":                 "127.0.0.1:1", // never dialed during wiring
		"BASHART_REDIS_PASSWORD":             "",
		"BASHART_REDIS_USERNAME":             "",
		"BASHART_REDIS_DB":                   "",
		"BASHART_REDIS_PREFIX":               "",
		"BASHART_SHUTDOWN_TIMEOUT":           "",
		"BASHART_BILLING_PROVIDER":           "", // unset => "disabled", injected by 0.1
		"BASHART_BILLING_REVIEW_STALE_AFTER": "",
		"BASHART_BILLING_AUTO_REFUND_CUTOFF": "",
		"BASHART_STORAGE_LOCAL_ROOT":         filepath.Join(dir, "objects"),
		"BASHART_STORAGE_LOCAL_PUBLIC_BASE_URL": "https://local.example.com",
		"BASHART_STORAGE_FREE_BUDGET_BYTES":  "",
		"BASHART_OAUTH_PROVIDERS_JSON":       "",
		"BASHART_AUTHZ_SCOPES":               "",
		"BASHART_GRANT_KEYS":                 strings.Repeat("ab", 32),
		"BASHART_ACCEPTED_GRANT_KEYS":        "",
		"BASHART_DESCRIPTOR_KEY":             strings.Repeat("cd", 32),
		"BASHART_CREDENTIAL_KEY":             strings.Repeat("ef", 32),
		"BASHART_SMTP_HOST":                  "",
		"BASHART_SMTP_PORT":                  "",
		"BASHART_SMTP_USERNAME":              "",
		"BASHART_SMTP_PASSWORD":              "",
		"BASHART_SMTP_FROM":                  "",
		// R02b: the Node-owned Agent worker edge is mandatory at startup; the
		// startup tests exercise wiring before any listener/platform dial, so
		// these values only need to satisfy config validation.
		"BASHART_AGENT_WORKER_URL":     "http://127.0.0.1:1",
		"BASHART_AGENT_PLATFORM_TOKEN": "test-agent-platform-token",
		"BASHART_AGENT_DELEGATION_KEY": "test-agent-delegation-key",
		"BASHART_AGENT_APPROVAL_KEY":   "test-agent-approval-key",
	}
}

// applyServerEnv sets every variable of one run() environment for the duration
// of the test; t.Setenv also makes these tests non-parallel.
func applyServerEnv(t *testing.T, env map[string]string) {
	t.Helper()
	for key, value := range env {
		t.Setenv(key, value)
	}
}

// These tests use a real SQLite file through the same OpenDatabase path the
// server uses. They set the process environment with t.Setenv, so they never run
// in parallel and each one restores the environment when it finishes.

func openSQLiteForTest(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := infra.OpenDatabase(infra.DatabaseConfig{
		Driver:          "sqlite",
		DSN:             dsn,
		MaxOpenConns:    1,
		MaxIdleConns:    1,
		ConnMaxLifetime: time.Minute,
		PingTimeout:     5 * time.Second,
	})
	if err != nil {
		t.Fatalf("open sqlite %q: %v", dsn, err)
	}
	t.Cleanup(func() { _ = infra.CloseDatabase(db) })
	return db
}

// migrationTables derives every table the embedded migrations create from
// migrations.All(), so a new 00006+ migration does not require editing a
// duplicated list here.
func migrationTables(t *testing.T) []string {
	t.Helper()
	all, err := migrations.All()
	if err != nil {
		t.Fatalf("migrations.All: %v", err)
	}
	re := regexp.MustCompile(`(?i)CREATE TABLE IF NOT EXISTS\s+([a-z0-9_]+)`)
	// A rebuild migration may create a staging table and rename it onto the real
	// table in the same migration; the staging name does not survive, so it is
	// not a table the post-migration schema must contain. 00074_storagequota.sql
	// is a greenfield schema that creates user_storage_grants /
	// user_storage_states / upload_reservations at their final shape directly,
	// with no staging table or rename flow; the rename-skip logic below stays as a
	// generic defensive measure for any future rebuild migration.
	renameRe := regexp.MustCompile(`(?i)ALTER TABLE\s+([a-z0-9_]+)\s+RENAME TO\s+([a-z0-9_]+)`)
	seen := map[string]bool{}
	var tables []string
	for _, migration := range all {
		renamedAway := map[string]bool{}
		for _, match := range renameRe.FindAllStringSubmatch(migration.SQL, -1) {
			renamedAway[strings.ToLower(match[1])] = true
		}
		for _, match := range re.FindAllStringSubmatch(migration.SQL, -1) {
			name := strings.ToLower(match[1])
			if renamedAway[name] || seen[name] {
				continue
			}
			seen[name] = true
			tables = append(tables, name)
		}
	}
	if len(tables) == 0 {
		t.Fatal("no CREATE TABLE found in migrations.All()")
	}
	return tables
}

// verifyMigratedSchema asserts the boot step produced a complete schema and
// returns the ledger versions in order. Every expected version comes from
// migrations.All(); the five signature tables are one per Slice 1 owner, and all
// tables the embedded SQL declares are checked too.
func verifyMigratedSchema(t *testing.T, ctx context.Context, db *sql.DB) []string {
	t.Helper()
	all, err := migrations.All()
	if err != nil {
		t.Fatalf("migrations.All: %v", err)
	}
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("read schema_migrations: %v", err)
	}
	defer rows.Close()
	var versions []string
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			t.Fatalf("scan schema_migrations: %v", err)
		}
		versions = append(versions, version)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("schema_migrations rows: %v", err)
	}
	want := make([]string, len(all))
	for i, migration := range all {
		want[i] = migration.Version
	}
	if !slices.Equal(versions, want) {
		t.Fatalf("schema_migrations versions = %v, want every version from migrations.All() = %v", versions, want)
	}

	tables := migrationTables(t)
	byName := make(map[string]bool, len(tables))
	for _, table := range tables {
		byName[table] = true
	}
	for _, table := range []string{"admin_audit_events", "system_settings", "users", "assets", "credit_accounts"} {
		if !byName[table] {
			t.Fatalf("signature table %q is not created by any embedded migration", table)
		}
	}
	for _, table := range tables {
		var name string
		if err := db.QueryRowContext(ctx,
			`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name); err != nil {
			t.Errorf("table %q missing after startup migrations: %v", table, err)
		}
	}
	return versions
}

// TestApplyMigrations_RealSQLiteIsReentrant pins the boot helper against a real
// temporary SQLite file: every embedded version is in schema_migrations, every
// table exists, and a second call is a no-op that does not add ledger rows.
func TestApplyMigrations_RealSQLiteIsReentrant(t *testing.T) {
	ctx := context.Background()
	db := openSQLiteForTest(t, filepath.Join(t.TempDir(), "startup.db"))

	if err := applyMigrations(ctx, db, "sqlite"); err != nil {
		t.Fatalf("first applyMigrations: %v", err)
	}
	first := verifyMigratedSchema(t, ctx, db)

	if err := applyMigrations(ctx, db, "sqlite"); err != nil {
		t.Fatalf("second applyMigrations must be a re-entrant no-op: %v", err)
	}
	second := verifyMigratedSchema(t, ctx, db)
	if !slices.Equal(first, second) {
		t.Fatalf("second apply changed the ledger: %v -> %v", first, second)
	}
}

// TestRun_RealSQLiteAppliesMigrationsBeforeServing is the production-shaped
// boot check: run() opens the configured SQLite database, applies migrations,
// builds Slice 1 (with the default "disabled" billing provider because
// BASHART_BILLING_PROVIDER is unset), and only then tries to listen. The listen
// address is deliberately invalid so run returns and the test can inspect the
// database the boot step left behind. If main.go skipped migrations, or skipped
// Billing, this test fails before reaching the listener.
func TestRun_RealSQLiteAppliesMigrationsBeforeServing(t *testing.T) {
	dir := t.TempDir()
	dsn := filepath.Join(dir, "run-startup.db")
	applyServerEnv(t, baseServerEnv(dir, dsn))

	err := run()
	if err == nil {
		t.Fatal("run() succeeded; the invalid listen address should fail after wiring")
	}
	if !strings.Contains(err.Error(), "listen:") {
		t.Fatalf("run() failed before reaching the listener (migrations or graph wiring broke): %v", err)
	}

	ctx := context.Background()
	db := openSQLiteForTest(t, dsn)
	verifyMigratedSchema(t, ctx, db)
}

// A persisted storage.system row is the runtime authority: the env local
// bootstrap block no longer has to agree with it, and the second startup adopts
// the persisted configuration without raising a consistency conflict. The
// persisted secret is sealed under the same platform association the runtime
// codec opens.
func TestRun_PersistedStorageSystemIsAdoptedWithoutEnvConflict(t *testing.T) {
	dir := t.TempDir()
	dsn := filepath.Join(dir, "persisted-storage.db")
	applyServerEnv(t, baseServerEnv(dir, dsn))
	if err := run(); err == nil || !strings.Contains(err.Error(), "listen:") {
		t.Fatalf("first run() = %v, want the invalid listen address to fail after wiring", err)
	}

	key, err := hex.DecodeString(strings.Repeat("ef", credential.KeySize))
	if err != nil {
		t.Fatalf("decode credential key: %v", err)
	}
	sealedSecret, err := credential.Seal(key, "policysettings:storage.system:access_key_secret", "sk-persisted")
	if err != nil {
		t.Fatalf("seal persisted secret: %v", err)
	}
	persisted := map[string]any{
		"driver":            "s3",
		"bucket":           "persisted-bucket",
		"endpoint":         "https://s3.example.com",
		"region":           "us-east-1",
		"access_key_id":    "ak-persisted",
		"access_key_secret": sealedSecret,
		"session_token":   "",
	}
	body, err := json.Marshal(persisted)
	if err != nil {
		t.Fatalf("marshal persisted config: %v", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = db.Exec(`INSERT INTO system_settings (key, value_json, updated_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		"storage.system", string(body), "test", now, now)
	if err != nil {
		t.Fatalf("seed persisted storage.system: %v", err)
	}
	_ = db.Close()

	applyServerEnv(t, baseServerEnv(dir, dsn))
	if err := run(); err == nil || !strings.Contains(err.Error(), "listen:") {
		t.Fatalf("second run() = %v, want the invalid listen address to fail after wiring (persisted config adopted, no env conflict)", err)
	}
}

// BASHART_REDIS_DRIVER=memory must skip the RESP client entirely: an empty
// BASHART_REDIS_ADDR (which the redis driver rejects) still reaches the listener.
func TestRun_MemoryRedisDriverReachesListenerWithoutAddr(t *testing.T) {
	dir := t.TempDir()
	dsn := filepath.Join(dir, "memory-redis-startup.db")
	env := baseServerEnv(dir, dsn)
	env["BASHART_REDIS_DRIVER"] = "memory"
	env["BASHART_REDIS_ADDR"] = ""
	applyServerEnv(t, env)

	err := run()
	if err == nil || !strings.Contains(err.Error(), "listen:") {
		t.Fatalf("run() = %v, want the invalid listen address to fail after wiring", err)
	}
	ctx := context.Background()
	db := openSQLiteForTest(t, dsn)
	verifyMigratedSchema(t, ctx, db)
}

// The SMTP factory builds a transport from the persisted mail_config shape;
// the capability only calls it after enabling the row, so an incomplete block
// must be an error rather than a nil sender.
func TestNewSMTPSender_FailsClosedOnIncompleteTransport(t *testing.T) {
	if _, err := infra.NewSMTPSender(mailmodel.TransportConfig{}); !errors.Is(err, infra.ErrInvalidConfig) {
		t.Fatalf("empty transport config error = %v, want ErrInvalidConfig", err)
	}
	if _, err := infra.NewSMTPSender(mailmodel.TransportConfig{Host: "smtp.example.com"}); !errors.Is(err, infra.ErrInvalidConfig) {
		t.Fatalf("partial transport config error = %v, want ErrInvalidConfig", err)
	}
	sender, err := infra.NewSMTPSender(mailmodel.TransportConfig{
		Host: "smtp.example.com", Port: 587, From: "noreply@example.com",
		Encryption: "starttls",
	})
	if err != nil || sender == nil {
		t.Fatalf("complete transport config = (sender nil=%t, err=%v), want a sender", sender == nil, err)
	}
}

// The env SMTP block only seeds mail_config while no row exists. Once an admin
// row is persisted, a later startup with different env values must leave it
// untouched: the persisted config is the runtime source of truth.
func TestRun_EnvBootstrapDoesNotOverridePersistedAdminConfig(t *testing.T) {
	dir := t.TempDir()
	dsn := filepath.Join(dir, "smtp-bootstrap-once.db")
	first := baseServerEnv(dir, dsn)
	first["BASHART_SMTP_HOST"] = "127.0.0.1"
	first["BASHART_SMTP_PORT"] = "2525"
	first["BASHART_SMTP_FROM"] = "noreply@example.com"
	applyServerEnv(t, first)
	if err := run(); err == nil || !strings.Contains(err.Error(), "listen:") {
		t.Fatalf("first run() = %v, want the invalid listen address to fail after wiring", err)
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// Simulate an admin saving a different configuration after bootstrapping.
	if _, err := db.Exec(`UPDATE mail_config SET host = 'admin-smtp.example.com', port = 465,
		encryption = 'tls', revision = 7 WHERE id = 'single'`); err != nil {
		db.Close()
		t.Fatalf("simulate admin save: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close sqlite: %v", err)
	}

	second := baseServerEnv(dir, dsn)
	second["BASHART_SMTP_HOST"] = "127.0.0.1"
	second["BASHART_SMTP_PORT"] = "2526"
	second["BASHART_SMTP_FROM"] = "other@example.com"
	applyServerEnv(t, second)
	if err := run(); err == nil || !strings.Contains(err.Error(), "listen:") {
		t.Fatalf("second run() = %v, want the invalid listen address to fail after wiring", err)
	}

	db, err = sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("reopen sqlite: %v", err)
	}
	defer db.Close()
	var host, encryption, fromEmail string
	var port, revision int
	if err := db.QueryRow(`SELECT host, port, encryption, from_email, revision FROM mail_config WHERE id = 'single'`).
		Scan(&host, &port, &encryption, &fromEmail, &revision); err != nil {
		t.Fatalf("read persisted mail_config: %v", err)
	}
	if host != "admin-smtp.example.com" || port != 465 || encryption != "tls" ||
		fromEmail != "noreply@example.com" || revision != 7 {
		t.Fatalf("env bootstrap overwrote the persisted admin config: host=%q port=%d encryption=%q from=%q revision=%d",
			host, port, encryption, fromEmail, revision)
	}
}

// A partial BASHART_SMTP_* block stops the process at configuration time, before
// the database is opened or a listener exists: mail cannot be half-enabled.
func TestRun_PartialSMTPConfigFailsBeforeWiring(t *testing.T) {
	dir := t.TempDir()
	dsn := filepath.Join(dir, "smtp-partial.db")
	env := baseServerEnv(dir, dsn)
	env["BASHART_SMTP_HOST"] = "smtp.example.com" // no port/from: partial
	applyServerEnv(t, env)

	err := run()
	if err == nil {
		t.Fatal("run() succeeded with a partial SMTP configuration")
	}
	if !errors.Is(err, infra.ErrInvalidConfig) {
		t.Fatalf("run() error = %v, want ErrInvalidConfig", err)
	}
	if !strings.Contains(err.Error(), "SMTP") {
		t.Fatalf("run() error = %v, want it to name the SMTP block", err)
	}
	if strings.Contains(err.Error(), "listen:") {
		t.Fatalf("run() reached the listener with an invalid SMTP block: %v", err)
	}
}

// A complete env SMTP block is a bootstrap default: startup seeds the persisted
// mail_config row (sealed password, STARTTLS required) once, then the runtime
// reads that row. Nothing dials the SMTP server at startup; the invalid listen
// address still fails after the whole graph is built.
func TestRun_ConfiguredSMTPIsBuiltWithoutDialingAtStartup(t *testing.T) {
	dir := t.TempDir()
	dsn := filepath.Join(dir, "smtp-configured.db")
	env := baseServerEnv(dir, dsn)
	env["BASHART_SMTP_HOST"] = "127.0.0.1"
	env["BASHART_SMTP_PORT"] = "2525"
	env["BASHART_SMTP_FROM"] = "noreply@example.com"
	env["BASHART_SMTP_USERNAME"] = "mailer"
	env["BASHART_SMTP_PASSWORD"] = "env-smtp-secret"
	applyServerEnv(t, env)

	err := run()
	if err == nil || !strings.Contains(err.Error(), "listen:") {
		t.Fatalf("run() = %v, want the invalid listen address to fail after wiring", err)
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open seeded sqlite: %v", err)
	}
	defer db.Close()
	var enabled, port, revision int
	var host, username, password, encryption, fromEmail string
	if err := db.QueryRow(`SELECT enabled, host, port, username, password, encryption, from_email, revision
		FROM mail_config WHERE id = 'single'`).
		Scan(&enabled, &host, &port, &username, &password, &encryption, &fromEmail, &revision); err != nil {
		t.Fatalf("read bootstrapped mail_config: %v", err)
	}
	if enabled != 1 || host != "127.0.0.1" || port != 2525 || username != "mailer" ||
		encryption != "starttls" || fromEmail != "noreply@example.com" || revision != 1 {
		t.Fatalf("bootstrapped mail_config = enabled:%d host:%q port:%d user:%q encryption:%q from:%q revision:%d",
			enabled, host, port, username, encryption, fromEmail, revision)
	}
	if password == "env-smtp-secret" || !strings.HasPrefix(password, "enc:v1:") {
		t.Fatalf("bootstrapped password is not sealed at rest: %q", password)
	}
}

// Stable worker-grant and descriptor keys are shared state: a missing or
// malformed value must stop the process before DB/Redis wiring instead of
// silently minting a per-process key that other instances cannot verify.
func TestRun_RejectsStableKeyProblemsBeforeWiring(t *testing.T) {
	cases := []struct {
		name  string
		env   string
		value string
		want  string
	}{
		{"missing grant keys", "BASHART_GRANT_KEYS", "", "BASHART_GRANT_KEYS"},
		{"malformed grant keys", "BASHART_GRANT_KEYS", "not-hex", "BASHART_GRANT_KEYS"},
		{"short grant keys", "BASHART_GRANT_KEYS", "abcd", "BASHART_GRANT_KEYS"},
		{"malformed accepted grant keys", "BASHART_ACCEPTED_GRANT_KEYS", "not-hex", "BASHART_ACCEPTED_GRANT_KEYS"},
		{"missing descriptor key", "BASHART_DESCRIPTOR_KEY", "", "BASHART_DESCRIPTOR_KEY"},
		{"malformed descriptor key", "BASHART_DESCRIPTOR_KEY", "abcd", "BASHART_DESCRIPTOR_KEY"},
		{"missing credential key", "BASHART_CREDENTIAL_KEY", "", "BASHART_CREDENTIAL_KEY"},
		{"malformed credential key", "BASHART_CREDENTIAL_KEY", "not-hex", "BASHART_CREDENTIAL_KEY"},
		{"short credential key", "BASHART_CREDENTIAL_KEY", strings.Repeat("ab", 31), "BASHART_CREDENTIAL_KEY"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			env := baseServerEnv(dir, filepath.Join(dir, "stable-keys.db"))
			env[tc.env] = tc.value
			applyServerEnv(t, env)
			err := run()
			if err == nil {
				t.Fatalf("run() succeeded with %s=%q", tc.env, tc.value)
			}
			if !errors.Is(err, infra.ErrInvalidConfig) {
				t.Fatalf("run() error = %v, want ErrInvalidConfig", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("run() error = %v, want it to name %s", err, tc.want)
			}
		})
	}
}

// The platform snapshot mapper projects the CDN delivery switches and the S3
// preset/path-style facts onto the infra StorageConfig; the mapper itself adds
// no storage rule.
func TestPlatformSnapshotToStorageConfigCarriesDelivery(t *testing.T) {
	snap := assembly.PlatformStorageRuntime{
		PlatformStorageConfig: assembly.PlatformStorageConfig{
			Driver:            "s3",
			Bucket:            "assets",
			Endpoint:          "https://s3.example.com",
			Region:            "eu-west-1",
			PathPrefix:        "assets",
			CDNBaseURL:        "https://cdn.example.com",
			CDNAuthMode:       "public",
			RequireCDN:        true,
			AllowPrivateProxy: true,
			AccessKeyID:       "ak",
			S3Preset:          "r2",
			PathStyle:         true,
		},
		AccessKeySecretPlain: "sk",
	}
	cfg := platformSnapshotToStorageConfig(snap, assembly.StorageTuning{})

	wantDelivery := infra.Delivery{
		Provider:          "s3",
		CDNBaseURL:        "https://cdn.example.com",
		CDNAuthMode:       "public",
		RequireCDN:        true,
		AllowPrivateProxy: true,
		PathPrefix:        "assets",
	}
	if cfg.Delivery != wantDelivery {
		t.Fatalf("Delivery = %+v, want %+v", cfg.Delivery, wantDelivery)
	}
	if cfg.S3.Bucket != "assets" || cfg.S3.Region != "eu-west-1" || cfg.S3.Preset != "r2" ||
		!cfg.S3.PathStyle || cfg.S3.CDNBaseURL != "https://cdn.example.com" {
		t.Fatalf("S3 = %+v", cfg.S3)
	}

	// The placement mapper projects its decoded fact set onto the same snapshot
	// shape before delegating to the platform mapper.
	placement := assembly.PlacementDriverConfig{
		Provider:          "qiniu",
		Bucket:            "assets",
		Endpoint:          "https://up-z0.qiniup.com",
		Region:            "z0",
		PathPrefix:        "assets",
		CDNBaseURL:        "https://media.example.com",
		CDNAuthMode:       "qiniu",
		RequireCDN:        true,
		AllowPrivateProxy: false,
		AccessKeyID:       "ak",
		AccessKeySecret:   "sk",
	}
	pcfg := placementToStorageConfig(placement, assembly.StorageTuning{})
	if pcfg.Delivery.Provider != "qiniu" || pcfg.Delivery.CDNAuthMode != "qiniu" ||
		!pcfg.Delivery.RequireCDN || pcfg.Delivery.PathPrefix != "assets" {
		t.Fatalf("placement Delivery = %+v", pcfg.Delivery)
	}
}
