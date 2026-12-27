# Node Agent management surface (B07)

Private Node HTTP surface + inbound gateway auth for the R02b Agent worker
(B02 §2/§4, B01 §2). Framework-free: only `node:http`, `node:crypto` and the
Node-owned store (`../store/index.js`). No Go `/agent/*` route is added,
removed or renamed; the gateway keeps the public contract and forwards to this
handler.

## Mounting (B08/B10)

```ts
import { createManagementHandler, readManagementConfigFromEnv } from './management/index.js';

const management = createManagementHandler({
  store, // AgentStore (same instance the scheduler/runtime uses)
  config: readManagementConfigFromEnv(env, { now: () => new Date() }),
  // optional session wake hub; runNodeRuntime wires one shared RunEvents
  sessionEvents,
});
// B08 runtime: runNodeRuntime(env, { store, managementHandler: management, ... })
// or standalone: management.createServer(); / createManagementServer({ store, config })
```

`ManagementHandler` is `{ handle(req, res): Promise<void>; createServer(): Server }`,
which matches B08's `ManagementHandlerLike` (`{handle}` shape). `handle` never
rejects. `config` accepts `{ delegationKey, clockSkewMs?, now?, ssePollIntervalMs?,
sseBatchLimit?, sessionEventsHeartbeatMs?, sessionEventsFallbackPollMs?,
defaultDefinitionId?, defaultDefinitionVersion? }`; the
delegation key is kept only in the handler closure (never in `ManagementService`,
the store, responses or logs). `readManagementConfigFromEnv` reads
`BASHART_AGENT_DELEGATION_KEY` (required) and `BASHART_AGENT_CLOCK_SKEW_MS`
(non-negative integer, default 5000). `createManagementHandler` throws before
serving on missing/invalid configuration or an incomplete store.
`createManagementHandler` / `createManagementService` also accept an optional
`sessionEvents` wake hub (`wake(key)` + `wait(key, ms, signal)`; `RunEvents`
from `worker/event-scheduler.ts` satisfies it). Without the hub, Session SSE
still works through its fallback poll.

## Inbound auth (`../auth/tokens.ts`)

Every request must carry the B02 §2 gateway headers:

- `X-Bashart-Agent-Contract-Version: 1` — missing/wrong -> `426`
  `contract_version_unsupported` (public `/agent/*` body `{"error":"contract_version_unsupported"}`;
  gateway-only `/internal/agent/approvals/*` uses the B02 platform envelope).
- `X-Bashart-Agent-User-ID` — required; the only trusted owner/subject. Missing
  -> `401 {"error":"unauthenticated"}` (platform code `unauthorized` internally).
- `X-Bashart-Agent-Delegation` — HS256 `AgentDelegation` v1 token
  (`aud=agent-worker`, `sub==User-ID`, `scope=agent`, `sid` optional, `iat/exp`
  whole epoch seconds). Constant-time signature compare, strict unpadded
  base64url, `iat/exp` within `clockSkewMs`. Missing/invalid/expired/mismatch ->
  `401 {"error":"unauthorized"}`; failures never echo the token.
- `X-Bashart-Agent-Request-ID` / `X-Bashart-Agent-Session-ID` are audit-only;
  `sid` in the delegation wins for `sessionId`.
- `X-Bashart-Agent-Approval-Credential` is read only on `decide` (approve) and
  stored opaquely; never serialized, logged or returned.

## Routes

| Method/path | Behaviour |
|---|---|
| `POST /agent/conversations/messages` | first send / continuation; Go-compatible fingerprint; replay from receipt; persists latest session delegation; returns `{session_id,message_id,revision,replayed}` (no `run_id`) |
| `GET /agent/sessions/{sid}/queue` | legacy `Queue` (`active_run_id` omitted when empty) |
| `GET /agent/sessions/{sid}/events` | Session SSE: `snapshot` on connect, then full-state `state` only when the queue/active-run fingerprint changes (see below) |
| `POST/PATCH /agent/sessions/{sid}/queue` | revision CAS pause/resume/promote; revision-only request bumps revision without changing paused (legacy no-op) |
| `PATCH /agent/sessions/{sid}/messages/{mid}` | edit queued message text (legacy wire field `text` only) |
| `DELETE /agent/sessions/{sid}/messages/{mid}`, `POST .../withdraw` | withdraw queued message; returns `{queue}` |
| `POST /agent/sessions/{sid}/archive` | idempotent archive; returns legacy `Session` |
| `DELETE /agent/sessions/{sid}` | soft delete + one cleanup attempt; `{session_id,deleted:true,cleanup_pending}` |
| `GET /agent/sessions` | `Sessions.List`: owner-scoped keyset page (`scope_type`, `scope_id`, `cursor`, `limit`; default 50, max 200); deleted rows excluded |
| `GET /agent/sessions/{sid}` | `Sessions.Get`: owner-scoped `Session` (cross-owner is the same 404 `session_not_found`) |
| `GET /agent/sessions/{sid}/history` | `Sessions.History`: keyset page of the session's runs (`cursor`, `limit`); `{runs,next_cursor?}` |
| `GET /agent/sessions/{sid}/messages` | session transcript: user rows from `agent_messages` plus one assistant turn per run rebuilt from public events only (`text_delta`/`tool_call`/`tool_result`/`terminal`); ascending keyset page (`cursor`, `limit`; default 50, max 200); `{messages,next_cursor?}`; withdrawn messages and internal events are not exposed |
| `GET /agent/sessions/{sid}/context` | context usage projection: the newest run with terminal usage supplies the reading (`usage` stays the run total). A confirmed checkpoint beats run totals: `source: "estimate"` with `used = tokens_after`. Without a newer checkpoint, the latest normal (non-compaction) model call's actual input (`last_chat_usage.input_tokens`) is `source: "provider"`. Legacy runs without `last_chat_usage` keep the old single-request/last-usage projection. Otherwise the unmeasured empty shape while raw `usage`/`model` stays visible; model facts come only from the frozen snapshot's `model` block, never the whole snapshot |
| `GET /agent/sessions/{sid}/trace` | run-aggregate trace (`scope: "run_total"`): one row per run that recorded terminal provider usage (newest first) plus stats. Runs persisted with `usage_breakdown` expose `chat`/`compaction` buckets (`steps`, input/output, reported cached/write counters, `cache_countable_input_tokens`); `cache_hit_ratio` then divides only the cached tokens of steps that actually reported them by that countable input, and is `null` when the denominator is zero. Legacy rows keep the run-total projection; stats aggregate the same buckets when present. A session without terminal usage returns `rows: []` and zero/`null` stats, not synthetic rows |
| `PATCH /agent/sessions/{sid}` | `Sessions.Rename`: body `{"title":"..."}`; trims the title, rejects empty/wrong-typed titles; returns `Session` |
| `GET /agent/sessions/{sid}/runs` | `{runs}` (Run DTOs, no events) |
| `GET /agent/runs/{rid}` | `{run, approvals}` (credential-free views; no events/lease state) |
| `POST /agent/runs/{rid}/cancel` | owner-authority cancel (no worker guard); `{run_id,status}`; idempotent on terminal runs |
| `GET /agent/runs/{rid}/events` | SSE over stored seq order (see below) |
| `POST /agent/approvals/{aid}/decide` | `decision` + `idempotency_key`/`Idempotency-Key`; returns legacy `ApprovalView` |
| `GET /internal/agent/approvals/{aid}` | gateway-only direct approval binding; owner-scoped; 404 for missing/cross-owner; platform error envelope |

`Sessions.List`, `Sessions.Get`, `Sessions.History` and `Sessions.Rename` are
mounted through the `ManagementService` facades (`listSessions`, `getSession`,
`sessionHistory`, `renameSession`). Unknown paths/methods keep the retired
handler's 404/405 split (e.g. wrong method on a queue route -> 405).

Public `/agent/*` errors use the legacy `{"error":"<reason>"}` shape with status
mapping `invalid 400`, `owner_inactive 403`, `not_found 404`,
`conflict/idempotency_conflict/queue_paused/approval_expired/lease_* /terminal/approval conflicts 409`,
`unavailable/internal/unknown 500`. Route reasons match the Go handler
(`send_failed`, `invalid_json`, `invalid_decision`, `queue_update_failed`,
`message_edit_failed`, `message_withdraw_failed`, `session_archive_failed`,
`session_delete_failed`, `session_cleanup_failed`, `session_not_found`,
`run_list_failed`, `run_not_found`, `approval_read_failed`, `cancel_failed`,
`approval_decision_failed`, `invalid_after`, `session_list_failed`,
`session_history_failed`, `session_rename_failed`, `invalid_cursor`,
`invalid_limit`, `invalid_title`, `session_messages_failed`, `session_context_failed`,
`session_trace_failed`, `session_events_failed`, ...). The internal introspection
route uses `{"error":{"code","message","retryable"}}` (`unauthorized`,
`contract_version_unsupported`, `not_found`, `internal`).

## DTO mapping notes

- Timestamps are UTC RFC3339Nano strings with trailing fractional zeros trimmed
  (Go `time.Time.MarshalJSON`); store fixed-width stamps are never exposed raw.
- `Run` carries `message_id` (the user message it was dispatched for), omits `model`/`skill_ids`/`budget_microcredits` when empty/zero, omits
  `error` unless code/message is set, omits `started_at`/`completed_at` when
  null; it never embeds events or control-lease fields.
- `ApprovalView` = `{id, run_id, tool_name, call_id, status, summary?, requested_at, decided_at?}`
  (`call_id` is the store `operationId`). The internal binding =
  `{id, owner_user_id, run_id, operation_id, target:{type,id}, definition_id,
  definition_version, tool_name, tool_version, call_digest, status, expires_at, summary}`.
- `Send` fingerprint is byte-compatible with Go `sendFingerprint`: SHA-256 hex of
  the Go `encoding/json` encoding of `{scope,session_id,text,selections,model_id,
  skill_ids,budget_microcredits,queue_mode}` (HTML escaping included), so
  migrated `agent_send_requests` rows replay idempotently.
- First send freezes `defaultDefinitionId`/`defaultDefinitionVersion`
  (`platform.agent`@1 per B02 §3.1) on the session. Model/skills/budget are
  passed through from the wire (`model_id` as sent, empty when omitted;
  `skill_ids` `[]`; `budget_microcredits` 0); `queue_mode` defaults to `"queue"`.
  **Profile default resolution (def.ModelID / max cost / effective skills) is
  not in the management layer** — B08/B10/B09 profile wiring must supply real
  defaults on dispatch/profile freeze or override `defaultDefinition*`.
- Send persists the verified delegation via
  `store.delegations.saveSessionDelegation` (on new sends and replays; a replay
  after session deletion still returns its receipt, save skipped on
  `not_found`). `issuedAt/expiresAt` come from the token `iat/exp`.
- Session read projections (`session-reads.ts`) use only the owner-scoped
  store rows (`listSessionMessages`, `listSessionRunsAscending`,
  `listSessionRunEvents`, `listSessionRunSnapshots`). The transcript merges
  user rows and run-derived assistant turns in creation order (`created_at`,
  then tie-breakers; opaque base64url JSON cursor). Context and trace parse
  only the frozen snapshot's `model` block and the `terminal` payload's
  `usage`/`last_usage`/`last_chat_usage`/`usage_breakdown` (`input_tokens`
  already includes cached tokens); a `checkpoint` payload supplies
  `tokens_before`/`tokens_after`. `usage_breakdown` counts completed model
  calls by purpose (chat vs compaction) and carries the cache-countable input
  of steps that reported `cached_tokens`. Missing or malformed data
  leaves the field absent/unmeasured; nothing is defaulted to a successful
  zero. Approval credentials, delegation tokens, internal event payloads and
  snapshot `recovery` entries never enter these DTOs.

## SSE

### Run SSE (`GET /agent/runs/{id}/events`)

`GET /agent/runs/{id}/events` (public, gateway forwards bytes/flushes):
snapshot frame first (`event: snapshot`, no `id`, `seq` = resume cursor,
`run` = current Run view), then stored events with `seq > after` and
`id: <seq>`, ascending. Cursor precedence: `after` > `after_seq` >
`Last-Event-ID`; invalid -> `400 invalid_after` (checked before run lookup).
Only `PUBLIC_RUN_EVENT_KINDS` (`text_delta`, `tool_call`, `tool_result`,
`status`, `terminal`) are emitted; `control_*`, `tool_batch`, `checkpoint` and
unknown kinds only advance the cursor. `terminal` carries the latest Run view
and is always the last frame; it ends the stream. An already-terminal run closes
after replay reaches `latest_seq` (or immediately when the cursor is at/after
it). Store read errors after headers close the stream. Client disconnect aborts
the poll sleep via an AbortController, clears timers/listeners and ends the
response. Poll interval/batch limit are config (defaults 200ms/100).

### Session SSE (`GET /agent/sessions/{sid}/events`)

Owned by `streamSessionEvents` (`management/sse.ts`). It is a **full-state**
stream for the session's queue and active run; it never carries deltas. Run
SSE is unchanged and remains the strict `seq` replay stream for
`text_delta`/`tool_call`/`tool_result`/`status`/`terminal`.

- Auth/ownership is the same gateway header check as every `/agent/*` route.
  The initial owner-scoped state read (`sessionEventsState`) happens **before**
  headers are committed: missing, foreign, soft-deleted or purged sessions are
  a JSON `404 {"error":"session_not_found"}` (other read failures map through
  `httpStatusForError` as `session_events_failed`). Non-GET on the route is
  `405 {"error":"method_not_allowed"}` with the existing 404/405 split.
- On success: `200`, `Content-Type: text/event-stream`, `Cache-Control: no-cache`,
  `Connection: keep-alive`, `X-Accel-Buffering: no`, `setNoDelay(true)`,
  `flushHeaders()`.
- Frame shape (both frames carry `id: <queue.revision>`):

  ```
  id: <queue.revision>
  event: snapshot|state
  data: {"kind":"snapshot"|"state","session_id":"<sid>","revision":<queue.revision>,"at":"<RFC3339Nano>","queue":<QueueDTO>,"active_run":<RunDTO|null>}
  ```

  The first frame is always `snapshot`; later frames are `state` and are sent
  only when the fingerprint changes:
  `(queue.revision, queue.paused, queue.active_run_id, active_run?.status, items[id:revision])`
  (items in server/queue order). Payload-only fields (e.g. text, Run
  `latest_seq`/`event_count`) ride along with the next frame but never trigger
  one by themselves.
- `active_run` is the existing `RunDTO` (including `message_id` and `status`),
  or `null`. Presentation projection: when the active run's stored status is
  `running` and `store.approvals.listRunApprovals(owner, run.id)` contains a
  `pending` approval, the frame reports `active_run.status: "pending_approval"`;
  once no pending approval remains it reports the stored `running` (or terminal)
  status again. All other Run fields stay `runDTO(run)` unchanged; the store's
  `RunStatus` union and Go are untouched.
- Heartbeat: while idle, write `: ping\n\n` every `heartbeatMs` (default
  **15000ms**, below the Go gateway's 30s write timeout). Any snapshot/state
  frame restarts the idle timer. A wake or timeout also re-reads the durable
  store; identical fingerprints never produce a frame.
- Wake hub + fallback: `runNodeRuntime` creates one `RunEvents` (or reuses an
  injected `options.sessionEvents`) and passes it to both the auto-wired
  management handler and `NodeScheduler` (`NodeSchedulerOptions.sessionEvents`).
  `ManagementService` wakes the session key after committed `send` (not on a
  replay), `updateQueue` (including the revision-only branch), `editMessage`,
  `withdrawMessage`, `cancelRun` (using `result.run.sessionId`),
  `decideApproval` (via `approval.runId` -> run session) and on session
  delete/cleanup. `NodeScheduler` wakes on message claim, run creation, running
  claim, run terminal/release, execution-promise settlement, rejected-message
  failure, maintenance approval expiry/session cleanup, and via
  `RuntimeBridgeInput.onSessionChanged` after `toolBatch`/`toolAdvance`/
  `terminal`/`cancel` commits. Wakeups are **hints only**: every wake/timeout
  re-reads SQLite/PostgreSQL, and without any hub (or with an injected
  management handler that was not given the hub) the stream still converges on
  its `fallbackPollMs` (default **5000ms**). The options
  `sessionEventsHeartbeatMs` / `sessionEventsFallbackPollMs` exist for tests.
- Deletion: when the session is soft-deleted or purged, the next read is
  `not_found`; the stream ends the response cleanly without fabricating a
  `state` frame. Client disconnect aborts the wait and releases all
  listeners/timers (`RunEvents.wait` cleanup + drain/close listeners), leaving
  `RunEvents.size === 0`.

## Approval decisions and the live guard

`ManagementService.decideApproval`:
1. reads the internal full approval (`getApprovalWithCredential`) to obtain
   `runId`/expiry — never serialized;
2. takes `guard = store.leases.currentGuard(owner, runId)`; when null it passes
   an always-invalid sentinel guard so the store refuses a **new** decision
   with `lease_lost` (mapped to `409 approval_decision_failed`) and writes
   nothing until a worker holds a live write generation (claim/re-register);
3. passes the gateway credential only for `approve` (opaque; stored in the
   internal credential column; `deny` clears it), and sets
   `credentialExpiresAt = approval.expiresAt` (B02 guarantee
   `credential.exp <= approval.expires_at`; Go `tools/invoke` still verifies the
   credential signature and its own `exp` as the final gate);
4. pure idempotent replays of an already-recorded decision (same owner+key+
   approval+decision, or same approval+same decision) are answered by the store
   without a live guard and without mutation; key/decision/approval conflicts
   are `409`.

Consequence: an approval on a run whose worker generation has died/expired
cannot receive a **new** decision until a worker re-claims/re-registers (replay
of an earlier decision still succeeds). Owner **cancel** deliberately does not
require a worker guard.

## Tests

`test/auth-tokens.test.ts` (pure token/header contract, includes a Go-gateway
signed token vector and a Go-generated send-fingerprint vector),
`test/management-http.test.ts`, `test/management-sse.test.ts` (real B03 SQLite
store via `test/store-helpers.ts`; Run SSE and Session SSE: snapshot/state
framing, fingerprinting, heartbeat, pending-approval projection, 404/405,
delete-close, disconnect cleanup and hub/fallback wakeups),
`test/management-session-reads.test.ts`
(transcript/context/trace reads, pagination, owner isolation, secret
non-leakage). `test/auth-helpers.ts` holds token/HTTP/SSE helpers (not a
`*.test.ts`).

VM3/main:

```
cd agent
npm ci
npm run build
node --test --test-timeout=120000 dist/test/auth-tokens.test.js dist/test/management-http.test.js dist/test/management-sse.test.js dist/test/management-session-reads.test.js
```

Scheduler/runtime wake regressions (SQLite + in-memory platform):

```
node --test --test-timeout=300000 dist/test/management-sse.test.js dist/test/management-http.test.js dist/test/scheduler-server.test.js dist/test/scheduler-dispatch.test.js dist/test/scheduler-runtime-bridge.test.js dist/test/scheduler-tool-runtime.test.js dist/test/scheduler-takeover.test.js
```
