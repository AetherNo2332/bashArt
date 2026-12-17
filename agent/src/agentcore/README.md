# Node AgentCore (B09)

Pure/injectable building blocks wired by B10 into the Node Agent worker. No module
here opens a database, reads Go tables, or performs network IO directly: platform
reads/writes go through the injected `PlatformPort`, durable state through the
injected `AgentStore` (B03). Nothing in this directory is imported by the store,
management, scheduler or worker packages.

## Public API (`agent/src/agentcore/index.ts`)

- `createSnapshotBuilder({ platform?, now?, staticProfile? }) -> BuildSnapshot`
  (`scheduler/types.ts` compatible) and `buildInitialSnapshot(input, options?) ->
  { snapshot, snapshotJson }`. Calls `platform.profile`, requires
  `owner_active === true && scope_enabled === true` (`owner_inactive` /
  `scope_not_enabled`), validates limits/models/tools, chooses the requested
  allowed model or the first profile model, lowers (never raises) the budget,
  narrows tools/skills, builds the canonical initial `Snapshot` (Go `snapshotDoc`
  key order, `message_id` in the user recovery entry, `checkpoint` omitted when
  absent), validates it with `validateRawFrame`, and rebuilds a continuation
  ledger from earlier terminal runs of the session (max 200 prior runs).
- `resolveSendDefaults(profile, { modelId?, budgetMicrocredits?, skillIds? })` and
  `resolveSendWireDefaults(profile, { model_id?, budget_microcredits?, skill_ids? })`
  fill B07 send defaults without exceeding the profile ceiling. B10's management
  service uses the wire variant.
- Static profile / system prompt: `DEFAULT_STATIC_PROFILE` (`platform.agent` @ v1,
  `DEFAULT_AGENT_SYSTEM_PROMPT`, no skills), `resolveStaticProfile`,
  `withAgentSystemPrompt`, `buildModelSystemPrompt`. The frozen Snapshot schema
  has no `system_prompt` field; the runtime bridge enricher appends the default
  prompt + context block to each model step request.
- Context: `fetchAndRunContext({ platform, ownerUserId, scope, selections,
  delegation, stepIndex?, tokenBudget?, seen?, signal? })`, pure
  `runContextProviders`, `renderContextBlock`, `mergeContextFragments`,
  `injectContextIntoRequest` (same reference when no fragments; non-system fields
  preserved), byte-preserving `injectContextIntoRequestJson`, one-shot
  `enrichModelRequest`, and stateful `createStepContextEnricher({ platform,
  staticProfile?, tokenBudget?, now? }) -> { enrich, contextRecord, clear }`.
  Required provider error/empty/invalid/over-budget throws `AgentCoreError`
  before any model call; optional failures/over-budget/duplicates are `omitted`.
  `contextErrorToBridge` maps `AgentCoreError` and `PlatformError` onto the
  worker's `{code, message, retryable}` shape (server.ts wiring).
- Recovery: `recoverRunSnapshot({ run, snapshot, store, platform? })`,
  `createRecoverySnapshotProvider(options?)` (B08 `recoverySnapshot` hook) and
  `buildContinuationRecovery({ runId, ownerUserId, sessionId, store })`.
  No durable progress returns the stored snapshot reference unchanged; progress
  is projected from confirmed events, durable `tool_batch` states, receipt
  results, the checkpoint and the terminal fact.
- Errors: `AgentCoreError` with stable `code`, `retryable`, `bridgeCode`,
  optional `provider`/`index`/`key`.

## B10 wiring (already in `agent/src/server.ts` / scheduler)

- `buildSnapshot = createSnapshotBuilder({ platform })`
- `recoverySnapshot = createRecoverySnapshotProvider({ platform })`
- `stepContext = createStepContextEnricher({ platform })`; `modelStepEnricher`
  returns `enriched.request` and maps thrown errors with `contextErrorToBridge`.
- `management/service.ts` calls `resolveSendWireDefaults` against the same
  platform profile authority before committing new sends.

## Recovery data-source notes

- B03 `tool_batch` payload is `{ batch_id, step_id, calls, decisions, next_index }`:
  it classifies the batch but does not persist per-call results. Tool results are
  taken from the durable `agent_receipts` journal (`succeeded`/`failed` +
  `resultJson`); an `intent` receipt is an unknown outcome and keeps the call
  pending so a later takeover reconciles through `tools/result` without
  re-executing. Optional `done`/`result` fields on a persisted call are honoured
  for parity with the old Go payload if recorded.
- Tool result content is projected to text/pinned-asset recovery parts only.
  Asset parts without a pinned `version` fail closed. Empty text parts are
  omitted because the frozen TS validator rejects empty `text`; a non-empty
  error message is used as the fallback text when a failed result has no content.
- `agent_run_checkpoints.through_entry_id` stores `index:N` from Pi compaction.
  Recovery maps it to the real active-branch entry id (`e_1..`) and fails closed
  when the index is out of range or the checkpoint's `confirmed_seq` is ahead of
  the run's confirmed position.
- Known boundary inherited from the worker: after a takeover the Pi branch
  contains a `CONTINUATION_PROMPT` message that is not a recovery ledger entry, so
  a checkpoint saved by a resumed worker can carry an `index:N` offset. Recovery
  never guesses; an out-of-range/off-branch index fails closed rather than
  trimming the wrong entry.
- The context enricher's retry cache and delivered-fragment set are memory-only
  (same as the old Go assembly cache). A process restart re-fetches read-only
  context; this is not a durable side effect.

## Local checks

```
cd agent
npm run typecheck
npm run build
node --test --test-timeout=30000 dist/test/agentcore-snapshot.test.js \
  dist/test/agentcore-context.test.js dist/test/agentcore-recovery.test.js
```

VM3 PostgreSQL/integration acceptance is owned by main and is not claimed here.
