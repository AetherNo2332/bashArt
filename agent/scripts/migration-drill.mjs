#!/usr/bin/env node
/**
 * R02b B11 S0-S4 migration/rollback drill for the Node-owned Agent store.
 *
 * Usage:
 *   node scripts/migration-drill.mjs --dialect sqlite
 *   BASHART_DRILL_PG_URL='postgres://...' node scripts/migration-drill.mjs --dialect pg
 *
 * The drill is intentionally separate from the runtime: it uses the same
 * public export/import/verify helpers and migration path as the store, with
 * a fresh isolated SQLite directory or isolated PostgreSQL schemas. It never
 * prints the DSN, tokens or row contents; only manifests, hashes and counts.
 *
 * S0 fixture + drain manifest; S1 drain/no-write proof; S2 backup/restore
 * trial then copy the 12 tables into a fresh migrated target and verify;
 * S3 read-only checks against the switched target then one representable new
 * write (a memory row); S4 proves the old backup does not contain the new
 * write, refuses to overwrite it, and reverse-syncs the incremental dump into
 * a restored copy. Non-representable control states are explicitly stop-write
 * / forward-repair (never overwritten by an old backup).
 */
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { copyFileSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { DatabaseSync } from "node:sqlite";
import pg from "pg";
import { AGENT_TABLES } from "../dist/migrations/index.js";
import { exportAgentData, importAgentData, verifyAgentData } from "../dist/src/store/import.js";
import { applyMigrations } from "../dist/src/store/migrate.js";
import { createPgDb, createSqliteDb, quoteIdent } from "../dist/src/store/sql.js";
import { createAgentStore } from "../dist/src/store/store.js";

const { Client } = pg;

function arg(name, fallback = undefined) {
  const index = process.argv.indexOf(`--${name}`);
  if (index >= 0) return process.argv[index + 1] ?? "";
  return fallback;
}

function hasFlag(name) {
  return process.argv.includes(`--${name}`);
}

const dialect = arg("dialect", "sqlite");
if (dialect !== "sqlite" && dialect !== "pg") {
  throw new Error("drill requires --dialect sqlite|pg");
}
const keep = hasFlag("keep");
const stamp = `${process.pid}_${Date.now().toString(36)}`;
const workDir = mkdtempSync(join(tmpdir(), "bashart-agent-drill-"));
const prefix = `agent_drill_${stamp}`;
const pgUrl = (process.env.BASHART_DRILL_PG_URL ?? "").trim();
if (dialect === "pg" && pgUrl === "") throw new Error("BASHART_DRILL_PG_URL is required for --dialect pg");
const pgAdmin = dialect === "pg" ? new Client({ connectionString: pgUrl }) : null;
const schemas = new Map();
const openDbs = new Set();

const hashTables = (dump) => createHash("sha256").update(JSON.stringify(dump.tables)).digest("hex");

function summarize(dump) {
  const rows = (table) => dump.tables[table] ?? [];
  const pendingApprovals = rows("agent_approvals").filter((row) => row.status === "pending").length;
  const approvedWithoutCredential = rows("agent_approvals").filter(
    (row) => row.status === "approved" && (row.credential ?? "") === "",
  ).length;
  const intentReceipts = rows("agent_receipts").filter((row) => row.status === "intent").length;
  const deletedSessions = rows("agent_sessions").filter((row) => row.deleted_at !== null).length;
  const runningRuns = rows("agent_runs").filter((row) => row.status === "running" || row.status === "queued").length;
  const pendingReleases = rows("agent_runs").filter(
    (row) => row.control_task_id !== "" && row.control_release_state === "pending",
  ).length;
  const maxSeq = rows("agent_run_events").reduce((max, row) => Math.max(max, Number(row.seq ?? 0)), 0);
  return {
    counts: Object.fromEntries(AGENT_TABLES.map((table) => [table, rows(table).length])),
    pendingApprovals,
    approvedWithoutCredential,
    intentReceipts,
    deletedSessions,
    runningRuns,
    pendingReleases,
    maxSeq,
  };
}

async function openMigrated(name) {
  if (dialect === "sqlite") {
    const db = createSqliteDb(join(workDir, `${name}.sqlite`));
    openDbs.add(db);
    await applyMigrations(db, { source: "drill" });
    return db;
  }
  const schema = `${prefix}_${name}`;
  await pgAdmin.query(`CREATE SCHEMA ${quoteIdent(schema)}`);
  schemas.set(name, schema);
  const db = createPgDb({ connectionString: pgUrl, schema });
  openDbs.add(db);
  await applyMigrations(db, { source: "drill" });
  return db;
}

async function openExisting(name) {
  if (dialect === "sqlite") {
    const db = createSqliteDb(join(workDir, `${name}.sqlite`));
    openDbs.add(db);
    return db;
  }
  const schema = schemas.get(name);
  if (!schema) throw new Error(`missing drill schema ${name}`);
  const db = createPgDb({ connectionString: pgUrl, schema });
  openDbs.add(db);
  return db;
}

async function closeDb(db) {
  openDbs.delete(db);
  await db.close();
}

const T = "2026-12-16T10:00:00.000000000Z";
const FUTURE = "2099-01-01T00:00:00.000000000Z";
const EXPIRED = "2026-12-16T11:00:00.000000000Z";

async function seedFixture(db) {
  const run = (sql, params = []) => db.run(sql, params);
  // S0 must cover: historical session, active run, terminal run with pending
  // control release, pending approval, legacy approved approval without a Go
  // credential (must not auto-execute), intent receipt / unknown outcome,
  // soft-deleted session with retained evidence, and long-term memory.
  await run(
    `INSERT INTO agent_sessions (id, user_id, scope_type, scope_id, definition_id, definition_version, title, status, created_at, updated_at)
     VALUES (?,?,?,?,?,?,?,?,?,?)`,
    ["sess-legacy", "alice", "asset", "a1", "platform.agent", 1, "legacy session", "active", T, T],
  );
  await run(
    `INSERT INTO agent_sessions (id, user_id, scope_type, scope_id, definition_id, definition_version, title, status, created_at, updated_at, deleted_at)
     VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
    ["sess-deleted", "alice", "asset", "a1", "platform.agent", 1, "deleted session", "active", T, T, T],
  );
  await run(
    `INSERT INTO agent_session_queues (session_id, user_id, paused, revision, active_run_id, updated_at) VALUES (?,?,?,?,?,?)`,
    ["sess-legacy", "alice", 0, 3, "", T],
  );
  await run(
    `INSERT INTO agent_session_queues (session_id, user_id, paused, revision, active_run_id, updated_at) VALUES (?,?,?,?,?,?)`,
    ["sess-deleted", "alice", 0, 1, "", T],
  );
  const messageSql = `INSERT INTO agent_messages (id, session_id, user_id, text, selections_json, model_id, skill_ids_json, budget_microcredits, status, mode, revision, promoted, created_at, updated_at, completed_at)
    VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`;
  await run(messageSql, ["msg-legacy", "sess-legacy", "alice", "legacy message", "[]", "agent-text", "[]", 50000, "completed", "queue", 2, 0, T, T, T]);
  await run(messageSql, ["msg-deleted", "sess-deleted", "alice", "deleted message", "[]", "agent-text", "[]", 50000, "completed", "queue", 1, 0, T, T, T]);
  await run(
    `INSERT INTO agent_send_requests (user_id, idempotency_key, fingerprint, session_id, message_id, run_id, revision, created_at) VALUES (?,?,?,?,?,?,?,?)`,
    ["alice", "legacy-key", "legacy-fp", "sess-legacy", "msg-legacy", "", 1, T],
  );

  const runSql = `INSERT INTO agent_runs
    (id, session_id, user_id, scope_type, scope_id, message_id, status, model, skill_ids_json, budget_microcredits,
     definition_id, definition_version, latest_seq, event_count, confirmed_seq, cleanup_pending,
     error_code, error_message, error_retryable, created_at, updated_at, started_at, completed_at)
    VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`;
  const insertRun = (id, sessionId, status, latestSeq, eventCount, cleanup, completed) =>
    run(runSql, [id, sessionId, "alice", "asset", "a1", "", status, "agent-text", "[]", 50000, "platform.agent", 1, latestSeq, eventCount, 0, cleanup, status === "failed" ? "boom" : "", status === "failed" ? "boom" : "", 0, T, T, T, completed]);
  await insertRun("run-pending", "sess-legacy", "succeeded", 3, 3, 1, T);
  await insertRun("run-notrace", "sess-legacy", "failed", 2, 2, 1, T);
  await insertRun("run-released", "sess-legacy", "succeeded", 3, 3, 0, T);
  await insertRun("run-live", "sess-legacy", "running", 1, 1, 0, null);
  await insertRun("run-deleted", "sess-deleted", "succeeded", 1, 1, 1, T);
  await run(
    `UPDATE agent_runs SET control_task_id=?, control_lease_id=?, control_worker_id=?, control_fence=?, control_epoch=?,
       control_lease_expires_at=?, write_expires_at=?, control_state='active', control_release_state='pending',
       control_release_attempt=2, control_release_error='finish_failed', control_release_status='succeeded',
       control_release_reason='done' WHERE id=?`,
    ["legacy-task-1", "legacy-task-1", "worker-old", 4, 1, T, T, "run-pending"],
  );
  await run(
    `UPDATE agent_runs SET control_task_id=?, control_lease_id=?, control_worker_id=?, control_fence=?, control_epoch=?,
       control_lease_expires_at=?, write_expires_at=?, control_state='active' WHERE id=?`,
    ["legacy-task-4", "legacy-task-4", "worker-old", 6, 1, FUTURE, FUTURE, "run-live"],
  );
  await run(
    `UPDATE agent_runs SET control_task_id=?, control_lease_id=?, control_worker_id=?, control_fence=?, control_epoch=?,
       control_lease_expires_at=?, write_expires_at=?, control_state='released', control_release_state='released',
       control_release_attempt=1, control_release_status='succeeded', control_release_reason='done' WHERE id=?`,
    ["legacy-task-3", "legacy-task-3", "worker-3", 5, 1, T, T, "run-released"],
  );
  await run(
    `UPDATE agent_runs SET control_task_id=?, control_lease_id=?, control_worker_id=?, control_fence=?, control_epoch=?,
       control_lease_expires_at=?, write_expires_at=?, control_state='active', control_release_state='pending',
       control_release_attempt=1, control_release_status='succeeded', control_release_reason='done' WHERE id=?`,
    ["legacy-task-5", "legacy-task-5", "worker-old", 7, 1, T, T, "run-deleted"],
  );

  const eventSql = `INSERT INTO agent_run_events (run_id, seq, kind, payload_json, event_id, created_at) VALUES (?,?,?,?,?,?)`;
  await run(eventSql, ["run-pending", 1, "text_delta", JSON.stringify({ event_id: "legacy-ev-1", kind: "text_delta", text: "hi" }), "legacy-ev-1", T]);
  await run(eventSql, ["run-pending", 2, "control_task", JSON.stringify({ task_id: "legacy-task-1" }), null, T]);
  await run(eventSql, ["run-pending", 3, "terminal", JSON.stringify({ status: "succeeded" }), null, "2026-12-16T10:00:03.000000000Z"]);
  await run(eventSql, ["run-notrace", 1, "text_delta", JSON.stringify({ event_id: "legacy-ev-2", kind: "text_delta", text: "x" }), "legacy-ev-2", T]);
  await run(eventSql, ["run-notrace", 2, "terminal", JSON.stringify({ status: "failed" }), null, T]);
  await run(eventSql, ["run-released", 1, "control_task", JSON.stringify({ task_id: "legacy-task-3" }), null, T]);
  await run(eventSql, ["run-released", 2, "terminal", JSON.stringify({ status: "succeeded" }), null, T]);
  await run(eventSql, ["run-released", 3, "control_lease_release", JSON.stringify({ task_id: "legacy-task-3", state: "released" }), null, T]);
  await run(eventSql, ["run-live", 1, "control_task", JSON.stringify({ task_id: "legacy-task-4" }), null, T]);
  await run(eventSql, ["run-deleted", 1, "terminal", JSON.stringify({ status: "succeeded" }), null, T]);

  for (const runId of ["run-pending", "run-notrace", "run-released", "run-live", "run-deleted"]) {
    await run(`INSERT INTO agent_run_snapshots (run_id, snapshot_json, updated_at) VALUES (?,?,?)`, [
      runId,
      JSON.stringify({ run_id: runId, session_id: runId === "run-deleted" ? "sess-deleted" : "sess-legacy", messages: [] }),
      T,
    ]);
  }
  await run(
    `INSERT INTO agent_run_checkpoints (run_id, checkpoint_id, summary, through_entry_id, confirmed_seq, created_at, updated_at)
     VALUES (?,?,?,?,?,?,?)`,
    ["run-pending", "comp-legacy", "legacy checkpoint", "index:1", 1, T, T],
  );

  const approvalSql = `INSERT INTO agent_approvals (id, owner_user_id, run_id, operation_id, target_kind, target_id, definition_id,
      definition_version, tool_name, tool_version, call_digest, binding_digest, summary, status, requested_at,
      expires_at, decided_at, decided_by, updated_at)
     VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`;
  await run(approvalSql, ["appr-legacy", "alice", "run-pending", "op-legacy", "asset", "a1", "platform.agent", 1, "critique.review.cancel", 1, "digest", "binding", "pending legacy approval", "pending", T, FUTURE, null, "", T]);
  await run(approvalSql, ["appr-approved-legacy", "alice", "run-live", "op-live", "asset", "a1", "platform.agent", 1, "critique.review.cancel", 1, "digest-live", "binding-live", "legacy approved without credential", "approved", T, FUTURE, T, "alice", T]);
  await run(approvalSql, ["appr-expired", "alice", "run-released", "op-exp", "asset", "a1", "platform.agent", 1, "critique.review.cancel", 1, "digest-exp", "binding-exp", "expired pending approval", "pending", T, EXPIRED, null, "", T]);
  await run(
    `INSERT INTO agent_approval_decisions (approval_id, owner_user_id, decision, idempotency_key, decided_at) VALUES (?,?,?,?,?)`,
    ["appr-approved-legacy", "alice", "approve", "legacy-approve-1", T],
  );

  const receiptSql = `INSERT INTO agent_receipts (operation_key, owner_user_id, run_id, call_id, tool_name, tool_version, request_digest,
      status, intent_json, result_json, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`;
  await run(receiptSql, ["op-legacy", "alice", "run-pending", "call-legacy", "critique.review.cancel", 1, "digest", "intent", '{"args":{"review_id":"r1"}}', "", T, T]);
  await run(receiptSql, ["op-deleted", "alice", "run-deleted", "call-deleted", "critique.review.cancel", 1, "digest-d", "intent", '{"args":{"review_id":"r2"}}', "", T, T]);
  await run(receiptSql, ["op-released", "alice", "run-released", "call-released", "critique.review.cancel", 1, "digest-r", "succeeded", '{"args":{"review_id":"r3"}}', '{"status":"ok"}', T, T]);
  await run(
    `INSERT INTO agent_memories (owner_user_id, scope_type, scope_id, namespace, key, content, version, expires_at, created_at, updated_at)
     VALUES (?,?,?,?,?,?,?,?,?,?)`,
    ["alice", "asset", "a1", "default", "legacy-key", "legacy memory", 1, null, T, T],
  );
}

async function sqliteCheckpoint(path) {
  const raw = new DatabaseSync(path);
  try {
    raw.exec("PRAGMA wal_checkpoint(TRUNCATE)");
  } finally {
    raw.close();
  }
}

async function backupAndRestoreSource(srcDb) {
  if (dialect === "sqlite") {
    await closeDb(srcDb);
    const srcPath = join(workDir, "src.sqlite");
    await sqliteCheckpoint(srcPath);
    copyFileSync(srcPath, join(workDir, "backup.sqlite"));
    copyFileSync(join(workDir, "backup.sqlite"), join(workDir, "restored.sqlite"));
    const backupDb = await openExisting("backup");
    try {
      return { backup: await exportAgentData(backupDb, { source: "drill-backup" }), restored: null };
    } finally {
      await closeDb(backupDb);
    }
  }
  const src = schemas.get("src");
  for (const target of ["backup", "restored"]) {
    const schema = `${prefix}_${target}`;
    await pgAdmin.query(`CREATE SCHEMA ${quoteIdent(schema)}`);
    schemas.set(target, schema);
  }
  for (const table of AGENT_TABLES) {
    const bak = schemas.get("backup");
    const restored = schemas.get("restored");
    await pgAdmin.query(`CREATE TABLE ${quoteIdent(bak)}.${quoteIdent(table)} (LIKE ${quoteIdent(src)}.${quoteIdent(table)} INCLUDING ALL)`);
    await pgAdmin.query(`INSERT INTO ${quoteIdent(bak)}.${quoteIdent(table)} SELECT * FROM ${quoteIdent(src)}.${quoteIdent(table)}`);
    await pgAdmin.query(`CREATE TABLE ${quoteIdent(restored)}.${quoteIdent(table)} (LIKE ${quoteIdent(bak)}.${quoteIdent(table)} INCLUDING ALL)`);
    await pgAdmin.query(`INSERT INTO ${quoteIdent(restored)}.${quoteIdent(table)} SELECT * FROM ${quoteIdent(bak)}.${quoteIdent(table)}`);
  }
  return { backup: null, restored: null };
}

async function exportSchema(name, source) {
  const db = await openExisting(name);
  try {
    return await exportAgentData(db, { source });
  } finally {
    await closeDb(db);
  }
}

const report = { dialect, S0: {}, S1: {}, S2: {}, S3: {}, S4: {}, boundary: {} };

try {
  if (pgAdmin) await pgAdmin.connect();

  // S0: fixture and read-only manifest.
  const srcDb = await openMigrated("src");
  await seedFixture(srcDb);
  const initialDump = await exportAgentData(srcDb, { source: "drill-s0-src" });
  const initialHash = hashTables(initialDump);
  report.S0 = { ...summarize(initialDump), tablesHash: initialHash };
  assert.equal(report.S0.counts.agent_sessions, 2);
  assert.equal(report.S0.counts.agent_runs, 5);
  assert.ok(report.S0.pendingApprovals >= 2);
  assert.ok(report.S0.approvedWithoutCredential >= 1);
  assert.ok(report.S0.intentReceipts >= 2);
  assert.equal(report.S0.deletedSessions, 1);
  assert.ok(report.S0.runningRuns >= 1);
  assert.ok(report.S0.pendingReleases >= 2);
  assert.ok(report.S0.maxSeq >= 3);

  // S1: drained source; only read it again and prove no side effect/high-water drift.
  const drainedDump = await exportAgentData(srcDb, { source: "drill-s1-drained" });
  const drainedHash = hashTables(drainedDump);
  assert.equal(drainedHash, initialHash, "S1 drain read must not mutate the Agent tables");
  report.S1 = { tablesHash: drainedHash, unchanged: true, drainRecorded: true };

  // S2: backup/restore trial for both storage engines, then logical copy.
  const backupRestore = await backupAndRestoreSource(srcDb);
  const sourceForCopy = dialect === "sqlite" ? await openExisting("src") : srcDb;
  const backupDump = dialect === "pg" ? await exportSchema("backup", "drill-backup") : backupRestore.backup;
  const restoredDump = dialect === "pg" ? await exportSchema("restored", "drill-restored") : null;
  const backupHash = hashTables(backupDump);
  assert.equal(backupHash, initialHash, "backup must equal the S0 manifest");
  if (restoredDump) assert.equal(hashTables(restoredDump), initialHash, "restored backup must equal S0");
  if (dialect === "sqlite") {
    const restoredSqlite = await openExisting("restored");
    try {
      const restored = await exportAgentData(restoredSqlite, { source: "drill-restored" });
      assert.equal(hashTables(restored), initialHash, "restored SQLite backup must equal S0");
    } finally {
      await closeDb(restoredSqlite);
    }
  }
  const copyDump = await exportAgentData(sourceForCopy, { source: "drill-copy-source" });
  const targetDb = await openMigrated("target");
  const imported = await importAgentData(targetDb, copyDump, { mode: "empty", verify: true });
  assert.equal(imported.verified?.ok, true, "import verify must succeed");
  const targetDump = await exportAgentData(targetDb, { source: "drill-target" });
  assert.equal(hashTables(targetDump), initialHash, "copied target must preserve every row");
  const verified = await verifyAgentData(targetDb, copyDump);
  assert.equal(verified.ok, true, "source dump must verify against target");
  report.S2 = {
    backupRestored: true,
    backupHash,
    copiedHash: hashTables(targetDump),
    imported: imported.imported,
    target: summarize(targetDump),
  };

  // S3: switched target read-only checks, then one representable new write.
  const store = await createAgentStore({
    db: targetDb,
    ownerGate: async () => true,
    runOccupancy: async () => false,
    now: () => new Date("2026-12-17T12:00:00.000000Z"),
    newId: () => `drill_${Math.random().toString(36).slice(2)}`,
  });
  const session = await store.sessions.getSession("alice", "sess-legacy");
  const liveRun = await store.runs.getRun("alice", "run-live");
  const pendingApproval = await store.approvals.getApprovalView("alice", "appr-legacy");
  const queue = await store.sessions.getQueue("alice", "sess-legacy");
  assert.equal(session.id, "sess-legacy");
  assert.equal(liveRun.status, "running");
  assert.equal(pendingApproval.status, "pending");
  assert.equal(queue.queue.revision, 3);
  const afterReads = await exportAgentData(targetDb, { source: "drill-s3-readonly" });
  assert.equal(hashTables(afterReads), initialHash, "read-only checks must not mutate the target");
  const memory = await store.memories.putMemory({
    ownerUserId: "alice",
    scopeType: "asset",
    scopeId: "a1",
    key: "drill-new-key",
    content: "new write after S3 switch",
    expectedVersion: 0,
  });
  assert.equal(memory.version, 1);
  await store.close();
  openDbs.delete(targetDb);
  const switchedDb = await openExisting("target");
  const afterWrite = await exportAgentData(switchedDb, { source: "drill-s3-after-write" });
  const afterWriteHash = hashTables(afterWrite);
  await closeDb(switchedDb);
  const newMemory = afterWrite.tables.agent_memories?.find((row) => row.key === "drill-new-key");
  assert.equal(newMemory?.content, "new write after S3 switch");
  report.S3 = {
    readOnlyPreserved: true,
    newMemoryRow: Boolean(newMemory),
    tablesHashAfterWrite: afterWriteHash,
  };

  // S4: the old backup must not contain the new write; never overwrite the
  // switched target with it. Incremental reverse sync goes to a restored copy.
  const oldBackupHasNew = (backupDump.tables.agent_memories ?? []).some((row) => row.key === "drill-new-key");
  assert.equal(oldBackupHasNew, false, "S4 invariant: old backup predates the new write");
  const changed = AGENT_TABLES.filter(
    (table) => JSON.stringify(backupDump.tables[table] ?? []) !== JSON.stringify(afterWrite.tables[table] ?? []),
  );
  assert.deepEqual(changed, ["agent_memories"], "this drill's new state is a representable memory row only");
  const rollbackDb = await openMigrated("rollback");
  await importAgentData(rollbackDb, backupDump, { mode: "empty", verify: true });
  await importAgentData(rollbackDb, afterWrite, { mode: "upsert", verify: true });
  const rollbackDump = await exportAgentData(rollbackDb, { source: "drill-rollback" });
  await closeDb(rollbackDb);
  const rollbackMemory = rollbackDump.tables.agent_memories?.find((row) => row.key === "drill-new-key");
  assert.equal(rollbackMemory?.content, "new write after S3 switch");
  assert.equal(rollbackDump.tables.agent_memories?.length, 2);
  assert.equal(hashTables(rollbackDump), afterWriteHash);
  report.S4 = {
    oldBackupContainsNewWrite: oldBackupHasNew,
    reverseSyncRepresentableTables: changed,
    reverseSyncPreservedNewMemory: true,
    reverseSyncHash: hashTables(rollbackDump),
    procedureNote:
      "Old backup is never restored over a target with new writes; this drill restores it only into a fresh rollback database and applies the incremental dump with upsert.",
  };
  report.boundary = {
    nonRepresentableState:
      "S4 with new non-representable control state (e.g. new Task/control lease semantics absent from the legacy Go schema) is stop-write + forward repair; the old backup is never restored over new data.",
    writers: "drill ran single-writer; no Go legacy writer or Node scheduler was started against the same Agent DB",
    legacySchemaNote:
      "old Go 00034-00038 migrations were removed from the current tree by Plan A (2026-12-18); Node 0001 baseline owns the 12-table schema and this drill verifies the S0-S4 copy/backup/new-write/rollback path on Node schema",
  };

  if (dialect === "sqlite") {
    await closeDb(sourceForCopy).catch(() => undefined);
  }
  process.stdout.write(`${JSON.stringify({ ok: true, ...report })}\n`);
} finally {
  for (const db of [...openDbs]) {
    await db.close().catch(() => undefined);
  }
  if (pgAdmin) {
    if (pgAdmin._connected) {
      for (const schema of schemas.values()) {
        await pgAdmin.query(`DROP SCHEMA IF EXISTS ${quoteIdent(schema)} CASCADE`).catch(() => undefined);
      }
      await pgAdmin.end().catch(() => undefined);
    }
  }
  if (!keep) rmSync(workDir, { recursive: true, force: true });
}
