# Node Agent store (B03)

Node/TypeScript ownership of the Agent-exclusive 12-table storage and its
migrations. The store is self-contained: it imports no management/HTTP/worker
module and never reads platform tables. B07 (management facades/SSE), B08
(scheduler, takeover, leases, maintenance) and B09 (memory) consume the barrel
`agent/src/store/index.ts` (compiled: `dist/src/store/index.js`).

The frozen contract is `docs/superpowers/plans/2026-12-17-r02b-b02-worker-contract.md`
(§2–§6). This document maps the implementation to it and lists the exact
operational/test commands.

---

## 1. Layout

```
agent/migrations/
  0001_baseline.ts                    # 12 Agent tables (Node-owned baseline; old Go 00034–00038 files removed 2026-12-18)
  0002_control_lease_and_credentials.ts  # control/lease/credential/delegation/meta
  index.ts                            # Migration types, MIGRATIONS, table lists
agent/src/store/
  index.ts        # public barrel (import everything from here)
  store.ts        # AgentStore facades, createAgentStore, createAgentStoreFromEnv
  core.ts         # StoreDeps, OwnerGate/RunOccupancy checks, lockRun, LeaseGuard
  sql.ts          # node:sqlite + pg adapters, placeholder rebind, introspection
  migrate.ts      # applyMigrations/schemaStatus/assertSchemaCurrent + agent_meta
  backfill.ts     # legacy event -> control fields / event_id backfill
  sessions.ts     # sessions, queue CAS, messages, atomic send
  runs.ts         # runs, snapshots, events, checkpoints, tool batches, terminal
  leases.ts       # §6 claim registration, renew, seal, release attempts, scans
  approvals.ts    # binding, decisions, opaque credentials, check/consume
  receipts.ts     # intent -> succeeded/failed journal
  memories.ts     # owner+scope+namespace memory operations
  delegations.ts  # per-session opaque delegation
  cleanup.ts      # E1–E3 deleted-session purge
  maintenance.ts  # E2 sweep: expire approvals -> retry releases -> cleanup
  import.ts       # S0–S4 export/import/verify helpers
  cli.ts          # migration / export / import CLI (migration role only)
  README.md
```

Dependencies added to `agent/package.json`: `pg` (runtime), `@types/pg` (dev).
SQLite uses Node's built-in `node:sqlite` (`DatabaseSync`), available on the
already-required Node `>=22.19.0`; no native addon is needed.

---

## 2. Configuration and database roles

Runtime (`createAgentStoreFromEnv(env, { ownerGate, runOccupancy, ... })`):

| Env | Meaning |
|---|---|
| `BASHART_AGENT_DB_URL` | PostgreSQL **runtime role** DSN. Exactly one of this or the SQLite path. |
| `BASHART_AGENT_SQLITE_PATH` | Agent-dedicated SQLite file (never the platform DB). |
| `BASHART_AGENT_DB_SCHEMA` | PostgreSQL schema; default `agent`. Must match `^[a-z_][a-z0-9_]*$`. |
| `BASHART_AGENT_CLOCK_SKEW_MS` | `CLOCK_SKEW_MS` used for `write_expires_at = expires_at - skew`; default `5000`. |

Migration/CLI (`agent/src/store/cli.ts`) **only**:

| Env | Meaning |
|---|---|
| `BASHART_AGENT_MIGRATION_DB_URL` | PostgreSQL **migration role** DSN. The runtime URL is deliberately not used. |
| `BASHART_AGENT_MIGRATION_SCHEMA` / `BASHART_AGENT_DB_SCHEMA` | Schema for the migration CLI (default `agent`). |
| `BASHART_AGENT_MIGRATION_SQLITE_PATH` | Agent SQLite file for CLI migrations/import/export (falls back to `BASHART_AGENT_SQLITE_PATH`, or `--sqlite <path>`). |

`createAgentStoreFromEnv` never reads the `BASHART_AGENT_MIGRATION_*` variables.
The CLI refuses a runtime-only PostgreSQL configuration and refuses when the
migration and runtime URLs are identical.

**PostgreSQL isolation.** Every pooled connection is opened with
`search_path=<schema>` only, so unqualified SQL cannot reach `public`/platform
tables. `createAgentStore` also runs `assertDedicatedAgentDatabase`: the
schema/file must contain only `agent_*` tables (SQLite `sqlite_*` internals are
ignored). A database with any other table is refused. The runtime also refuses
to start when the migration ledger is missing, has pending versions, or has
checksum drift.

**SQLite isolation.** Use a dedicated file. The same `assertDedicatedAgentDatabase`
guard refuses a file containing non-`agent_*` tables. WAL + `busy_timeout`
(default 5s) + `BEGIN IMMEDIATE` serialize writers across processes; all
operations on one adapter are also serialized by an in-process mutex.

**Role provisioning (B11 / VM3, not automated here).** Example (run by the
operator, not by Node):

```sql
CREATE ROLE agent_migrator LOGIN PASSWORD '...';
CREATE ROLE agent_runtime LOGIN PASSWORD '...';
CREATE SCHEMA agent AUTHORIZATION agent_migrator;
GRANT USAGE ON SCHEMA agent TO agent_runtime;
ALTER DEFAULT PRIVILEGES FOR ROLE agent_migrator IN SCHEMA agent
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO agent_runtime;
-- after `migrate up`:
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA agent TO agent_runtime;
REVOKE CREATE ON SCHEMA public FROM agent_runtime;
```

The runtime role needs only DML on the `agent` schema (no DDL, no access to
platform tables). The migration role is used only by the CLI. The application
never logs or prints DSNs or tokens.

**Trusted gates.** `createAgentStore` requires both:

- `ownerGate(ownerUserId) => Promise<boolean> | boolean` — the trusted identity
  account-status check. `false` or a thrown error refuses new work with
  `owner_inactive` (fail closed). Per-call `ownerActive` overrides it where an
  input has the field. Cleanup never consults this gate.
- `runOccupancy(ownerUserId, runId) => Promise<boolean> | boolean` — the Task
  in-flight read (E3). `true` or a thrown error retains the evidence.

---

## 3. Migrations

```
node dist/src/store/cli.js up
node dist/src/store/cli.js status
node dist/src/store/cli.js export --out <dump.json>
node dist/src/store/cli.js import --in <dump.json> [--upsert] [--no-verify]
```

`up` is idempotent. It creates the version ledger `agent_schema_migrations`
(`version`, `name`, `checksum`, `applied_at`, `source`) and applies pending
migrations in one transaction each. Repeating `up` returns `applied: []`; a
ledger row whose checksum differs from the code fails closed.

- **0001 baseline**: the 12 Agent tables and indexes. The historical Go
  `00034–00038_agent.sql` source files were removed from the current tree by
  Plan A (2026-12-18); Node owns this baseline DDL and no runtime reads Go files.
- **0002 control/lease/credentials** (all `ADD COLUMN` with defaults, so old
  rows survive):
  - `agent_runs`: `control_task_id`, `control_lease_id`, `control_worker_id`,
    `control_fence`, `control_epoch`, `control_lease_expires_at`,
    `write_expires_at`, `control_state` (`none|active|sealed|released|abandoned`),
    `control_sealed_at`, `control_renewed_at`, `control_release_state`
    (`''|pending|released|abandoned`), `control_release_attempt`,
    `control_release_error`, `control_release_status`, `control_release_reason`,
    `control_release_last_attempt_at`, `control_release_next_attempt_at`,
    `control_release_at`, `cancel_requested`, `cancel_reason`,
    `cancel_requested_at`.
  - `agent_approvals`: `credential` (opaque), `credential_expires_at`,
    `credential_updated_at`, `consumed_at`.
  - `agent_run_events`: `event_id` (nullable) + unique `(run_id, event_id)`
    (multiple NULLs allowed; legacy worker events are backfilled from payload).
  - New tables: `agent_session_delegations` (opaque per-session delegation),
    `agent_meta` (`schema_version`, `schema_source`, `imported_*`).
  - Indexes: takeover/release/cleanup scans on `agent_runs`, event
    `(run_id, kind, seq)`, deleted-session keyset, approval/receipt owner+run.
- **Legacy upgrade** (for pre-Plan-A databases only; old Go migration files are
  no longer shipped): on a database with the old 12 tables and no ledger, 0001
  is a no-op (`IF NOT EXISTS`), 0002 adds missing columns (introspected, so it
  also tolerates a partially-applied legacy DB) and backfills from the old
  event log: latest `control_task` → `control_task_id`; latest
  `control_lease_release` → release state/attempt/error/worker/fence; a bound
  control Task on a terminal run with no release trace becomes `pending` with
  `next_attempt_at=now` (so cleanup blocks and maintenance retries). Old rows
  are never deleted or overwritten.

`schemaStatus` / `assertSchemaCurrent` are exported for startup checks.
`createAgentStore` calls `assertSchemaCurrent` by default (`checkSchema:false`
only for tests/tools).

### Import / export / verify (S0–S4 helpers)

`exportAgentData(db)` dumps the 12 tables ordered by PK (`format:
bashart-agent-data`, `version: 1`). `importAgentData(db, dump, {mode:'empty'|'upsert',
verify?:boolean, backfillLegacy?:boolean})` validates column names against the
target schema, inserts in dependency order in one transaction, runs the legacy
backfill, writes `agent_meta.imported_*`, and verifies by default.
`verifyAgentData(db, dump)` compares row counts, PK sets, owner sets, per-run
max event seq and row content (for the dump's columns), returning
`{ok, tables, maxSeq, mismatches}`. `mode:'empty'` refuses a non-empty target;
`upsert` merges by PK. The CLI wraps these commands.

Node-only tables (`agent_session_delegations`, `agent_meta`) are not part of
the 12-table copy; delegation tokens are intentionally not migrated (a session
refreshes its delegation), and `agent_meta` records import metadata.

---

## 4. Store API

`const store = await createAgentStore({ db, ownerGate, runOccupancy, now?, newId?, leaseSkewMs? })`
(or `createAgentStoreFromEnv(env, { ownerGate, runOccupancy, ... })`).
`store.db`, `store.ctx`, `store.close()`, `store.schemaStatus()`.
Records are plain JSON values; timestamps are fixed-width UTC strings
(`2026-12-17T12:00:00.000000000Z`) so lexicographic and chronological order
agree with legacy rows.

### 4.1 `store.sessions` (B07)

| Method | Notes |
|---|---|
| `sendFirst(input)` | Atomic first send (session + queue + message + send_request) or continuation. Same owner+key+body → `{replayed:true,...}`; different body → `idempotency_conflict`. No Run is created. Replay works while suspended; new sends/continuations require active owner. |
| `lookupSendReplay(owner, key, fingerprint)` | Read-only replay lookup. |
| `createSession(input)` | Owner-gated session + queue creation. |
| `getSession(owner, id)` | Owner-scoped; soft-deleted rows return with `deletedAt`. |
| `listSessionsPage(owner, {scopeType?, scopeId?, cursor?, limit?})` | Keyset `(updated_at DESC, id DESC)`, opaque cursor; excludes deleted. |
| `runs.listSessionRunsPage(owner, sessionId, {cursor?, limit?})` | Keyset `(created_at DESC, id DESC)` page of one session's runs for Sessions.History; opaque cursor. |
| `renameSession(owner, id, title)`, `archiveSession(owner, id)`, `softDeleteSession(owner, id)` | Idempotent archive/delete; delete marks runs `cleanup_pending=1` in the same tx. |
| `getQueue(owner, sessionId)` | `{queue, messages}`; withdrawn messages excluded. |
| `updateQueue({ownerUserId, sessionId, expectedRevision, paused?, promoteMessageId?})` | Queue revision CAS; pause allowed for suspended owner; resume/promote require active owner. |
| `editQueuedMessage({ownerUserId, sessionId, messageId, expectedRevision, text?, selectionsJson?, modelId?, skillIdsJson?, budgetMicrocredits?, mode?})` | Only `queued` messages; at least one editable field. |
| `withdrawMessage(owner, sessionId, messageId, expectedRevision)` | Only `queued`; queue revision CAS. |
| `claimQueuedMessage(owner, sessionId, messageId, expectedRevision, {ownerActive?}?)` | `queue_paused` unless promoted; owner gate. |
| `getMessage(owner, id)` | Owner-scoped. |
| `nextDispatchableMessages(limit?)`, `nextClaimedMessagesWithoutRun(limit?)` | Scheduler scans; caller still CAS-claims/starts and checks the owner gate per item. |

### 4.2 `store.runs` (B07 read/SSE, B08 runtime)

`run.control` carries the whole lease/release view (`taskId`, `leaseId`,
`workerId`, `fence`, `epoch`, `leaseExpiresAt`, `writeExpiresAt`, `state`,
`releaseState`, `releaseAttempt`, `releaseError`, `releaseNextAttemptAt`, …).

| Method | Guard | Notes |
|---|---|---|
| `createRun(input)`, `startRunForMessage(input)` | owner gate | Queued run (+ optional snapshot atomically). `startRunForMessage` binds claimed message + queue `active_run_id`; derives scope/definition from session. |
| `getRun(owner, id)`, `listSessionRuns(owner, sessionId, limit?)`, `listSessionRunsForRecovery(owner, sessionId, limit)` | — | Recovery variant does not clamp the limit. |
| `getRunControlTask(owner, runId)` | — | `not_found` if no bound control Task. |
| `nextQueuedRunsWithoutControlTask(limit?)` | — | `control_task_id=''` replacement for the old event-based scan. |
| `markRunRunning(guard, owner, runId)` | guard + owner gate | queued → running; idempotent if already running. |
| `saveRunSnapshot(guard, owner, runId, json)`, `getRunSnapshot(owner, runId)` | guard on write | Upsert JSON snapshot. |
| `appendRunEvent(guard, owner, runId, kind, payloadJson?)` | guard | Raw next seq; `latest_seq` CAS. |
| `appendWorkerEvents(guard, owner, runId, events)` | guard | `eventId` idempotency: seen+identical = accepted without new row; seen+different = `duplicate_event` and whole batch rolled back; advances `confirmed_seq`. |
| `confirmRunSeq(guard, owner, runId, seq)` | guard | Monotonic max; `seq > latest_seq` is `invalid`. |
| `listRunEventsAfter(owner, runId, afterSeq, limit?)` | — | Strict `seq > afterSeq`, ascending; another owner = `not_found`. |
| `readRunStream({ownerUserId, runId, afterSeq?, limit?})` | — | `{run, events, terminal}` SSE helper. |
| `saveRunCheckpoint(guard, owner, runId, input)`, `getRunCheckpoint(owner, runId)` | guard on write | One current checkpoint; same id+content accepted idempotently; stale replacements ignored; `checkpoint` event appended atomically. |
| `saveToolBatch(guard, owner, runId, batchId, payloadJson)`, `getToolBatch(owner, runId, batchId)` | guard on write | Append-only `tool_batch` events; latest matching `batch_id` returned. |
| `finishRunTerminal(guard, owner, runId, {status, finalText?, errorCode?, errorMessage?, errorRetryable?, usage?, reason?})` | guard | Unique terminal CAS + terminal event + queue/message cleanup + pending release fields in one tx. Same status replay → `{duplicate:true}` no mutation; different status → `lease_lost`. |
| `cancelRun(owner, runId, reason?, {guard?}?)` | management | Owner-authority terminal transition (see §5.3); `duplicate:true` for any already-terminal run. Optional `guard` adds the §6 check. |
| `requestCancel(owner, runId, reason?)` | management | Durable cancel intent only (`cancelRequested`), no status change. |

Event kinds: public SSE kinds are exported as `PUBLIC_RUN_EVENT_KINDS`
(`text_delta`, `tool_call`, `tool_result`, `status`, `terminal`) and
`isPublicRunEventKind(kind)`. Internal kinds (`control_task`,
`control_lease_release`, `tool_batch`, `checkpoint`) are exported as
`INTERNAL_RUN_EVENT_KINDS` and must be filtered by B07.

### 4.3 `store.leases` (B08, B07 helper)

| Method | Notes |
|---|---|
| `registerControlClaim({ownerUserId, runId, taskId, leaseId, fence, workerId, expiresAt, ownerActive?, now?})` | Locks the run row. Rejects terminal runs (`terminal_conflict`), unexpired previous writer (`lease_held`, retryable), or a lease expiring within skew (`lease_lost`). Exact same claim retry is idempotent (same epoch; can extend deadline). Otherwise assigns `epoch = old+1`. `writeExpiresAt = expiresAt - leaseSkewMs`. |
| `renewControlClaim({ownerUserId, runId, workerId, fence, epoch, taskId?, leaseId?, expiresAt, ownerActive?, now?})` | Only before the old `write_expires_at`; never changes holder/fence/epoch; new deadline = new expiry − skew. |
| `sealControlClaim({ownerUserId, runId, workerId, fence, epoch, taskId?, leaseId?, now?})` | Planned handoff: current holder moves the local write deadline to now and sets state `sealed`; old guard then fails. Idempotent for the holder; non-holder = `lease_lost`. |
| `currentGuard(owner, runId, now?)` | Returns `{workerId, fence, epoch, taskId, leaseId}` for the live holder or `null`. B07 uses this for `decideApproval`/optional `cancelRun` guard. |
| `getRunControl(owner, runId)` | Lease/release projection. |
| `recordReleaseAttempt({ownerUserId, runId, taskId, leaseId?, workerId, fence, status, reason, converged, already?, errorCode?, now?})` | Records one Go `control/release` outcome for a terminal run. Failure attempts use `releaseBackoffMs` (30s,60s,120s,240s,300s,300s,300s); the 8th failure → `abandoned`; a later converged outcome moves it to `released`. Mismatched task/fence or non-terminal run = `conflict`. |
| `listPendingControlReleases({limit?, dueBefore?, now?})` | Due `pending` rows (plus legacy `''` release state with a bound task); `leaseId` falls back to `taskId` for legacy rows. |
| `listExpiredControlClaims({limit?, now?})` | Non-terminal `active` runs whose write deadline has passed (takeover scan helper). |

Constants/helpers: `MAX_RELEASE_ATTEMPTS = 8`, `RELEASE_BACKOFF_MS`,
`releaseBackoffMs(attempt)`, `maintenanceBackoffMs(failures, baseMs?, capMs?)`
(30s,60s,120s,240s,300s cap).

### 4.4 `store.approvals` (B07 internal read/decide, B09/B10 check/consume)

| Method | Notes |
|---|---|
| `createApproval(guard, input)` | Guarded; unique `(run_id, operation_id)`; returns the credential-free `ApprovalView`. |
| `getApproval(owner, id)`, `getApprovalView(owner, id)`, `listRunApprovals(owner, runId)` | Credential-free `ApprovalView` (`hasCredential` only) — safe for API projections. |
| `getApprovalWithCredential(owner, id)` | **Internal full record incl. opaque credential.** Never serialize to a client or log it. |
| `decideApproval({ownerUserId, approvalId, decision, idempotencyKey, credential?, credentialExpiresAt?, guard, now?})` | Guard required for a new decision. Owner+key idempotency; same approval+same decision replay; same key/different approval or decision = `idempotency_conflict`; expired pending is marked `expired` then `approval_expired`; deny clears credential; approve stores opaque credential. Pure replays need no live guard and never mutate without one. |
| `checkApproval(owner, approvalId, bindingDigest, now?)` | Approved + unexpired + matching binding + stored credential (and credential expiry if set); returns `{approval view, credential, alreadyConsumed}`; otherwise `approval_pending|approval_denied|approval_expired|approval_mismatch|approval_invalid`. |
| `consumeApproval({guard, ownerUserId, approvalId, bindingDigest, now?})` | Guarded; records `consumed_at`; idempotent for the same approval (bound to one operation); returns the credential. |
| `expirePendingApprovals(limit?, now?)` | Maintenance expiry sweep (`pending` past `expires_at` → `expired`); lets cleanup progress. |

### 4.5 `store.receipts` (B09/B10)

`beginReceipt(guard, input)` → `{receipt, created}`; same owner+key+request
identity (owner, run, call, tool, version, digest) replays; different digest or
same `(run, call)` under another key = `conflict`; writes `intent` before side
effects. `completeReceipt(guard, owner, key, resultJson)` and
`failReceipt(guard, owner, key, resultJson)` are guarded; succeeded is
immutable, failed cannot be completed; `getReceipt(owner, key)`,
`listPendingReceipts(owner, runId)`, `listRunReceipts(owner, runId)`.

### 4.6 `store.memories` (B09)

`getMemory(owner, scopeType, scopeId, key, {namespace?, includeExpired?, now?})`,
`putMemory({ownerUserId, scopeType, scopeId, namespace?, key, content, expiresAt?,
expectedVersion?})` (`undefined` = upsert; `0` = create-only; `>0` = CAS; version
starts at 1 and increments), `deleteMemory(owner, scopeType, scopeId, key,
namespace?)`, `listMemories({ownerUserId, scopeType, scopeId, namespace?,
includeExpired?, keyPrefix?, limit?, cursor?, now?})` → `{items, nextCursor}`
(ordered `namespace, key`), `purgeMemories({ownerUserId, scopeType?, scopeId?,
namespace?, expiredBefore?})`.

### 4.7 `store.delegations` (internal)

`saveSessionDelegation({sessionId, ownerUserId, delegation, issuedAt?, expiresAt,
now?})` (session must be live and belong to the owner), `getSessionDelegation`
(internal token; caller checks expiry), `getValidSessionDelegation(owner,
sessionId, now?)` (null when expired), `deleteSessionDelegation`. The delegation
string is opaque; never log or return it publicly.

### 4.8 `store.cleanup` / `store.maintenance` (B08)

- `cleanup.cleanupDeletedSessions(limit?)` → `{cleaned, errors}`; bounded
  keyset scan over deleted sessions; a session is purged only when every run is
  terminal, no receipt is unresolved (`intent`/unknown), no approval is pending
  (`approved|denied|expired` are resolved), no bound control Task is unreleased
  (`pending|abandoned|missing` block; only `released` unblocks), and
  `runOccupancy` says not busy (a thrown occupancy error retains the evidence).
  The `DELETE agent_sessions ... WHERE deleted_at IS NOT NULL` is the purge
  claim, so concurrent passes cannot double count. Failed receipts count as
  resolved (old Go behaviour); Task/Billing/provider evidence lives in its own
  domain and is never read/deleted here.
- `cleanup.cleanupSession(owner, sessionId)` → `true` when purged/already gone,
  `false` when not deleted or still blocked.
- `maintenance.retryPendingControlReleases(limit, releaseControl, now?)` →
  `{converged, failed, abandoned, errors}`; `releaseControl.release({...})`
  returns `{converged, already?}` (or throws; error code recorded).
- `maintenance.runMaintenance({limit?, releaseControl?, now?})` →
  `{cleanedSessions, pendingReleasesConverged, pendingReleasesFailed,
  pendingReleasesAbandoned, expiredApprovals, errors}`. Order: expire pending
  approvals → retry due releases → cleanup (so a just-released run can be
  cleaned in the same pass).
- `startMaintenanceLoop(store.maintenance, {intervalMs?, limit?, releaseControl?,
  onReport?, onError?, now?})` → `{firstSweep, tick(), stop()}`: a convenience
  B08 loop that runs one sweep **immediately** at startup, then every
  `intervalMs`; a sweep with errors backs off 30s..5m, a clean sweep resets the
  interval, and `stop()` cancels future timers. `tick()` is serialized with an
  in-flight sweep.

**B08 loop guidance (E2):** call `runMaintenance` **immediately at startup**
(the old loop starts with a zero `nextMaintenance` and sweeps on the first
tick), then every `BASHART_AGENT_MAINTENANCE_INTERVAL_MS` (default 30s). On a
non-empty `errors` / thrown failure, schedule the next sweep with
`maintenanceBackoffMs(consecutiveFailures)` (30s → 60s → 120s → 240s → 300s cap)
while dispatch continues; reset failures after a clean pass. A restarted
process starts with zero delay and re-scans durable state. `listPendingControlReleases`
and `listExpiredControlClaims` are also exported for custom scheduler scans.

---

## 5. §6 lease takeover invariants (how they are enforced)

1. **Registration before execution.** B08 calls Go `control/claim`, then
   `store.leases.registerControlClaim(...)`; only after it succeeds may the
   worker read the snapshot / execute / call Go. `write_expires_at = expires_at
   - leaseSkewMs`. If `write_expires_at <= now`, registration is refused.
2. **Every worker-generation write** (`markRunRunning`, snapshots, raw/worker
   events, confirm seq, checkpoints, tool batches, receipts begin/complete/fail,
   approval create/decide/consume, `finishRunTerminal`) locks the run row
   (`SELECT ... FOR UPDATE` on PG / `BEGIN IMMEDIATE` on SQLite) and checks:
   run non-terminal, `control_state='active'`, `control_worker_id == guard.workerId`,
   `control_fence == guard.fence`, `control_epoch == guard.epoch` (and
   task/lease ids when supplied), and `now < write_expires_at`. Any failure is
   `lease_lost` and the transaction throws before mutating anything.
3. **Takeover rules.** A new claim cannot register while the previous writer's
   `write_expires_at` is unexpired (unless the exact same claim is retried, or
   the previous holder sealed/released it). Crash takeover therefore waits for
   the old deadline; `epoch` is monotonic per run. Planned handoff: old holder
   `sealControlClaim` (local deadline in the past) → Go `control/release` of the
   old Task → new holder claims/registers.
   A Task generation that already held write permission can never be
   resurrected: re-registering the same `fence` after its deadline passed, or
   after it was sealed/released/abandoned, is refused (`lease_lost`); a fresh
   Go Task claim with a new fence is required. (The same-claim retry above is
   only accepted while that generation is still active and unexpired.)
4. **Renew** updates only before the old `write_expires_at`, never changes
   holder/fence/epoch, and never extends beyond `new_expires_at - skew`.
5. **Terminal** (`finishRunTerminal`) writes the terminal event, run status,
   queue/message cleanup and `control_release_state='pending'` (+ attempt 0,
   next attempt now) in one transaction. Release failure never rolls the run
   back. `recordReleaseAttempt` moves pending → released/abandoned (8 attempts,
   30s..5m backoff); `abandoned` keeps the row and blocks cleanup.
   `recordReleaseAttempt` also adopts the first Task claim observed for a
   terminal run that has no local control association (a queued Task claimed
   after the run was already canceled): it stores the task/lease/worker/fence
   and a pending release trace so E2 retries it. Planned handoff on a
   non-terminal run uses `sealControlClaim` → Go `control/release`; there is no
   terminal release trace to record (the new holder's registration replaces
   the old control fields).
6. **Owner cancel** (`cancelRun`) is a management terminal transition that does
   not require a worker generation (a dead worker must not make a run
   uncancellable). It locks the same run row and cannot overwrite an existing
   terminal state. It accepts an optional `guard`; B07 may pass
   `leases.currentGuard(owner, runId)` to apply the generation check. After any
   terminal transition all guarded writes fail `lease_lost`. `requestCancel`
   only records an intent.

**Known contract consequences / notes**

- Completing a receipt after the run became terminal returns `lease_lost` per
  §6; the `intent` row is retained and blocks cleanup. Reconciliation must go
  through the Go `tools/result` lookup (B10/main); the store does not silently
  mark unknown receipts resolved.
- `decideApproval` requires a guard for a new decision. B07 obtains it with
  `leases.currentGuard(owner, approval.runId)`; if the run has no live
  generation, the decision is refused (`lease_lost`) until a worker claims or
  re-registers. Pure idempotent replays of an already-recorded decision return
  the original result without a guard and without mutating.
- `expirePendingApprovals` is a maintenance state transition (`pending` →
  `expired`) and is not a worker-generation write.
- `confirmRunSeq` refuses `seq > latest_seq` (stricter than the old Go store,
  which allowed a future confirmation).
- `sendFirst` validates first-send scope/definition before checking a replay
  (same order as old Go); a replay request must carry the same body fields.

---

## 6. Errors

`AgentStoreError` has `code: StoreErrorCode` and `retryable`. Branch on `code`,
never on message text. `toPlatformErrorCode(code)` maps to the frozen B02
vocabulary:

| store code | platform code |
|---|---|
| `invalid`, `not_found`, `conflict`, `idempotency_conflict`, `owner_inactive`, `lease_lost`, `unavailable`, `internal` | same |
| `queue_paused`, `lease_held`, `terminal_conflict`, `duplicate_event` | `conflict` |
| `approval_pending` | `approval_required` |
| `approval_denied`, `approval_mismatch`, `approval_invalid`, `approval_consumed` | `approval_invalid` |
| `approval_expired` | `approval_expired` |

DB driver errors are wrapped as `internal` without SQL parameters or DSNs; the
original error is kept only as the non-enumerable `cause`. Unique-constraint
detection unwraps `cause` (used for concurrent send/approval/receipt retries).

---

## 7. Verification

Local (SQLite only; no VM3/PostgreSQL connection):

```
cd agent
npm ci                      # or npm install (pg, @types/pg)
npm run typecheck
npm run build
npm run test:store          # 39 SQLite tests: store-sqlite, store-lease-sqlite, store-cleanup-sqlite, store-migration
```

VM3 PostgreSQL live tests (must be run by main/B11; locally skipped without the
env var):

```
cd agent
npm ci
npm run build
BASHART_TEST_PG_DSN='postgres://<role>:<password>@<host>:<port>/<db>' npm run test:store:pg
```

The PG test creates and drops its own schemas
(`agent_b03_<pid>_<base36>` and `..._imp`) and does not touch platform tables.
It covers migrations twice + schema columns, concurrent first-send idempotency
(unique index across two pools), concurrent control-claim registration
(`FOR UPDATE`, one winner, one `lease_held`), superseded-generation refusal,
expiry takeover, concurrent terminal transitions (one terminal event),
cancel-vs-finish race, release + cleanup, and PG export → import → verify/upsert.

VM3 migration commands (migration role only; runtime role separate):

```
# SQLite (dedicated Agent file):
BASHART_AGENT_MIGRATION_SQLITE_PATH=/path/agent.sqlite node dist/src/store/cli.js up
BASHART_AGENT_MIGRATION_SQLITE_PATH=/path/agent.sqlite node dist/src/store/cli.js status
# PostgreSQL:
BASHART_AGENT_MIGRATION_DB_URL='postgres://<migration-role>:...@<host>:<port>/<db>' \
BASHART_AGENT_MIGRATION_SCHEMA=agent node dist/src/store/cli.js up
# S2 copy / verification:
... cli.js export --out /tmp/agent-dump.json
... cli.js import --in /tmp/agent-dump.json   # add --upsert for incremental re-sync
```

Runtime (B07/B08/B09) uses `BASHART_AGENT_DB_URL` or
`BASHART_AGENT_SQLITE_PATH` and `createAgentStoreFromEnv` with the trusted
`ownerGate` and `runOccupancy`; it never uses the migration credentials.

**Local results recorded by B03:** `npm run typecheck` PASS; `npm run build`
PASS; `npm run test:store` PASS (39 tests, SQLite); `npm run test:store:pg`
skipped locally because `BASHART_TEST_PG_DSN` was not set. PostgreSQL live
results are owned by main on VM3 and are not claimed here.

---

## 8. Not implemented / cross-scope notes

- No HTTP/DTO mapping, SSE framing, scheduler loop, Pi execution, Go platform
  client, or role provisioning in this layer (B04–B08/B11 own those). B07 maps
  the store records to the frozen DTOs and filters public/internal event kinds.
- No migration of Node-only tables (`agent_session_delegations`, `agent_meta`)
  in the 12-table dump; delegation tokens are intentionally not migrated.
- PostgreSQL live tests are written but not executed locally; VM3 must run the
  command above and record the result. SQLite cannot substitute for PG
  acceptance (AGENTS.md §10).
- `RunOccupancy` is an injected port; B08/B10 must wire the real Task in-flight
  query. `OwnerGate` must be wired to the trusted Identity/owner check.
- Role grants/schema provisioning are operator steps (example in §2); the
  migration CLI does not create roles or change passwords.
- `agent_run_events.event_id` is nullable; only worker events carry it. Other
  events rely on unique `(run_id, seq)` and the run-row CAS.
- The store does not parse or verify approval credential signatures (Go signs
  and verifies; Node stores the opaque string). `checkApproval` only enforces
  binding, approval status/TTL, credential presence and optional
  `credentialExpiresAt`.
- `cancelRun` management terminal path and `expirePendingApprovals` are the
  documented non-worker-generation state writes; see §5.3/§5 notes. If a
  stricter reading of §6 is required, B07 should pass `currentGuard` to
  `cancelRun` and route decisions through the live guard as implemented.
