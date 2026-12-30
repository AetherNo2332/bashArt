/**
 * Read-only projections for the session transcript, context usage and trace
 * (B17). Every value comes from the owner-scoped store rows the management
 * service already loaded; nothing is synthesized to fill a missing field.
 *
 *  - Transcript: user rows from `agent_messages` (withdrawn excluded) plus one
 *    assistant turn per run rebuilt from the public event kinds only
 *    (`text_delta`, `tool_call`, `tool_result`, `terminal`). Internal events
 *    (`checkpoint`, `tool_batch`, `control_*`) never reach the transcript DTO.
 *  - Context: `measured` is true only for a real reading (a single-model-request
 *    run's provider input tokens, or the run's latest checkpoint estimate);
 *    otherwise the unmeasured empty shape is returned while raw run usage may
 *    still be exposed for transparency.
 *  - Trace: one row per run that recorded terminal provider usage. Rows are run
 *    aggregates (`scope: 'run_total'`); per-step request fields that are not
 *    persisted stay absent instead of being fabricated as zeros.
 */
import {
  AgentStoreError,
  isPublicRunEventKind,
  type Message,
  type Run,
  type RunEvent,
} from '../store/index.js';
import {
  rfc3339Nano,
  type RunErrorDTO,
  type SessionCheckpointDTO,
  type SessionContextDTO,
  type SessionContextModelDTO,
  type SessionMessageDTO,
  type SessionMessagePageDTO,
  type SessionMessageToolCallDTO,
  type SessionTraceDTO,
  type SessionTraceRowDTO,
  type SessionTraceStatsDTO,
  type SessionUsageBreakdownDTO,
  type SessionUsageBucketDTO,
  type SessionUsageDTO,
} from './dto.js';

const DEFAULT_MESSAGE_LIMIT = 50;
const MAX_MESSAGE_LIMIT = 200;

/** Five-part lexicographic sort key: createdAt, kind rank, then tie-breakers. */
export type MessageSortKey = readonly [string, string, string, string, string];

export interface TranscriptEntry {
  key: MessageSortKey;
  message: SessionMessageDTO;
}

export interface SnapshotRow {
  runId: string;
  snapshotJson: string;
}

function isNonNegativeInt(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0;
}

function parseJsonObject(json: string): Record<string, unknown> | null {
  try {
    const parsed: unknown = JSON.parse(json);
    if (parsed !== null && typeof parsed === 'object' && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>;
    }
  } catch {
    // Malformed legacy payloads contribute no fields.
  }
  return null;
}

function payloadString(payload: Record<string, unknown> | null, field: string): string {
  if (payload === null) return '';
  const value = payload[field];
  return typeof value === 'string' ? value : '';
}

function compareText(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0;
}

function compareKeys(a: MessageSortKey, b: MessageSortKey): number {
  for (let index = 0; index < a.length; index += 1) {
    const order = compareText(a[index]!, b[index]!);
    if (order !== 0) return order;
  }
  return 0;
}

function compareRuns(a: Run, b: Run): number {
  return compareText(a.createdAt, b.createdAt) || compareText(a.id, b.id);
}

export function encodeMessageCursor(key: MessageSortKey): string {
  return Buffer.from(JSON.stringify(key), 'utf8').toString('base64url');
}

export function decodeMessageCursor(cursor: string): MessageSortKey {
  let parsed: unknown;
  try {
    parsed = JSON.parse(Buffer.from(cursor, 'base64url').toString('utf8'));
  } catch {
    throw new AgentStoreError('invalid', 'invalid message cursor');
  }
  if (
    !Array.isArray(parsed) ||
    parsed.length !== 5 ||
    !parsed.every((part) => typeof part === 'string') ||
    Number.isNaN(Date.parse(parsed[0] as string))
  ) {
    throw new AgentStoreError('invalid', 'invalid message cursor');
  }
  return parsed as unknown as MessageSortKey;
}

function groupEvents(runs: readonly Run[], events: readonly RunEvent[]): Map<string, RunEvent[]> {
  const known = new Set(runs.map((run) => run.id));
  const grouped = new Map<string, RunEvent[]>();
  for (const event of events) {
    if (!known.has(event.runId)) continue;
    const list = grouped.get(event.runId);
    if (list) list.push(event);
    else grouped.set(event.runId, [event]);
  }
  for (const list of grouped.values()) list.sort((a, b) => a.seq - b.seq);
  return grouped;
}

interface AssistantParts {
  text: string;
  toolCalls: SessionMessageToolCallDTO[];
  compaction?: SessionMessageDTO['compaction'];
}

/**
 * Rebuild one assistant turn following the same grouping rules as the live
 * run-event reducer: text deltas append (a blank line after tool/status
 * activity), tool calls/results upsert by call id or name, and
 * `terminal.final_text` fills the text only when no delta text was recorded.
 */
function aggregateAssistant(events: readonly RunEvent[]): AssistantParts {
  let text = '';
  let afterTool = false;
  let finalText = '';
  const toolCalls: SessionMessageToolCallDTO[] = [];
  let compaction: SessionMessageDTO['compaction'];

  for (const event of events) {
    if (!isPublicRunEventKind(event.kind)) continue;
    const payload = parseJsonObject(event.payloadJson);
    switch (event.kind) {
      case 'text_delta': {
        const delta = payloadString(payload, 'text');
        if (delta === '') break;
        const separator = afterTool && text.trim() !== '' ? '\n\n' : '';
        text = `${text}${separator}${delta}`;
        afterTool = false;
        break;
      }
      case 'tool_call': {
        const callId = payloadString(payload, 'call_id').trim();
        const name = payloadString(payload, 'name').trim();
        const callText = payloadString(payload, 'text');
        const index = toolCalls.findIndex((tool) =>
          callId !== '' ? tool.id === callId : name !== '' && tool.name === name,
        );
        if (index < 0) {
          const entry: SessionMessageToolCallDTO = {
            id: callId !== '' ? callId : `tool:${event.seq}`,
            name: name !== '' ? name : 'tool',
          };
          if (callText !== '') entry.call_text = callText;
          toolCalls.push(entry);
        } else {
          const tool = toolCalls[index]!;
          if (name !== '') tool.name = name;
          if (callText !== '') tool.call_text = callText;
        }
        afterTool = true;
        break;
      }
      case 'tool_result': {
        const callId = payloadString(payload, 'call_id').trim();
        const name = payloadString(payload, 'name').trim();
        const status = payloadString(payload, 'status');
        const resultText = payloadString(payload, 'text');
        const index = toolCalls.findIndex((tool) =>
          callId !== '' ? tool.id === callId : name !== '' && tool.name === name,
        );
        if (index < 0) {
          toolCalls.push({
            id: callId !== '' ? callId : name !== '' ? name : `tool:${event.seq}`,
            name: name !== '' ? name : 'tool',
            result_status: status,
            result_text: resultText,
          });
        } else {
          const tool = toolCalls[index]!;
          tool.result_status = status;
          tool.result_text = resultText;
        }
        afterTool = true;
        break;
      }
      case 'terminal': {
        const terminalText =
          payloadString(payload, 'text') ||
          payloadString(payload, 'final_text') ||
          payloadString(payload, 'message');
        if (terminalText !== '') finalText = terminalText;
        afterTool = true;
        break;
      }
      default: {
        // `status` resets the live reducer's after-tool flag without adding text.
        const status = payloadString(payload, 'status');
        if (status === 'compacting') compaction = { status: 'running' };
        else if (status === 'compacted') compaction = { status: 'done' };
        else if (status === 'compaction_failed') compaction = { status: 'failed' };
        afterTool = true;
        break;
      }
    }
  }
  if (text.trim() === '' && finalText.trim() !== '') text = finalText;
  return { text, toolCalls, ...(compaction !== undefined ? { compaction } : {}) };
}

function runErrorDTO(run: Run): RunErrorDTO | undefined {
  if (run.errorCode === '' && run.errorMessage === '') return undefined;
  return { code: run.errorCode, message: run.errorMessage, retryable: run.errorRetryable };
}

/** Build the merged, chronologically ordered transcript of one session. */
export function buildSessionTranscript(
  messages: readonly Message[],
  runsInput: readonly Run[],
  events: readonly RunEvent[],
): TranscriptEntry[] {
  const userMessages = messages
    .filter((message) => message.status !== 'withdrawn')
    .slice()
    .sort((a, b) => compareText(a.createdAt, b.createdAt) || compareText(a.id, b.id));
  const userById = new Map(userMessages.map((message) => [message.id, message]));
  const runs = runsInput.slice().sort(compareRuns);
  const eventsByRun = groupEvents(runs, events);
  const entries: TranscriptEntry[] = [];

  for (const message of userMessages) {
    const dto: SessionMessageDTO = {
      id: message.id,
      session_id: message.sessionId,
      kind: 'user',
      author: 'user',
      text: message.text,
      created_at: rfc3339Nano(message.createdAt),
      status: message.status,
    };
    if (message.modelId.trim() !== '') dto.model_id = message.modelId.trim();
    if (message.reasoningLevel.trim() !== '') dto.reasoning_level = message.reasoningLevel.trim();
    entries.push({ key: [message.createdAt, '0', message.id, '', ''], message: dto });
  }

  for (const run of runs) {
    const parts = aggregateAssistant(eventsByRun.get(run.id) ?? []);
    const error = runErrorDTO(run);
    if (
      parts.text.trim() === '' &&
      parts.toolCalls.length === 0 &&
      error === undefined &&
      parts.compaction === undefined
    ) {
      continue;
    }
    const dto: SessionMessageDTO = {
      id: `run:${run.id}`,
      session_id: run.sessionId,
      kind: 'assistant',
      author: 'agent',
      text: parts.text,
      created_at: rfc3339Nano(run.createdAt),
      run_id: run.id,
      run_status: run.status,
    };
    if (run.startedAt !== null && run.startedAt !== '') dto.started_at = rfc3339Nano(run.startedAt);
    if (run.completedAt !== null && run.completedAt !== '') dto.completed_at = rfc3339Nano(run.completedAt);
    if (error !== undefined) dto.error = error;
    if (parts.toolCalls.length > 0) dto.tool_calls = parts.toolCalls;
    if (parts.compaction !== undefined) {
      let compactionStatus = parts.compaction.status;
      if (compactionStatus === 'running') {
        // A terminal run cannot leave a compaction notice spinning.
        compactionStatus =
          run.status === 'succeeded'
            ? 'done'
            : run.status === 'canceled'
              ? 'cancelled'
              : 'failed';
      }
      dto.compaction = { status: compactionStatus };
    }
    const origin = userById.get(run.messageId);
    const key: MessageSortKey =
      origin !== undefined
        ? [run.createdAt, '1', origin.createdAt, origin.id, run.id]
        : [run.createdAt, '1', '', '', run.id];
    entries.push({ key, message: dto });
  }

  entries.sort((a, b) => compareKeys(a.key, b.key));
  return entries;
}

/** Keyset page over the chronological transcript (ascending; default 50, max 200). */
export function pageTranscript(
  entries: readonly TranscriptEntry[],
  options: { cursor?: string; limit?: number } = {},
): SessionMessagePageDTO {
  let limit = options.limit ?? DEFAULT_MESSAGE_LIMIT;
  if (limit <= 0) limit = DEFAULT_MESSAGE_LIMIT;
  if (limit > MAX_MESSAGE_LIMIT) limit = MAX_MESSAGE_LIMIT;

  let start = 0;
  if (options.cursor !== undefined && options.cursor !== '') {
    const after = decodeMessageCursor(options.cursor);
    start = entries.findIndex((entry) => compareKeys(entry.key, after) > 0);
    if (start < 0) start = entries.length;
  }
  const page = entries.slice(start, start + limit);
  const out: SessionMessagePageDTO = { messages: page.map((entry) => entry.message) };
  if (page.length > 0 && start + page.length < entries.length) {
    out.next_cursor = encodeMessageCursor(page[page.length - 1]!.key);
  }
  return out;
}

function parseSnapshotModel(snapshotJson: string): SessionContextModelDTO | undefined {
  if (snapshotJson === '') return undefined;
  const snapshot = parseJsonObject(snapshotJson);
  if (snapshot === null) return undefined;
  const model = snapshot['model'];
  if (model === null || typeof model !== 'object' || Array.isArray(model)) return undefined;
  const record = model as Record<string, unknown>;
  const id = typeof record['id'] === 'string' ? record['id'] : '';
  const contextWindow = record['context_window'];
  const maxOutputTokens = record['max_output_tokens'];
  if (id === '') return undefined;
  if (typeof contextWindow !== 'number' || !Number.isSafeInteger(contextWindow) || contextWindow <= 0) return undefined;
  if (
    typeof maxOutputTokens !== 'number' ||
    !Number.isSafeInteger(maxOutputTokens) ||
    maxOutputTokens < 0
  ) {
    return undefined;
  }
  return { id, context_window: contextWindow, max_output_tokens: maxOutputTokens };
}

function parseUsageField(payload: Record<string, unknown> | null, field: string): SessionUsageDTO | undefined {
  if (payload === null) return undefined;
  const raw = payload[field];
  if (raw === null || typeof raw !== 'object' || Array.isArray(raw)) return undefined;
  const usage = raw as Record<string, unknown>;
  const input = usage['input_tokens'];
  const output = usage['output_tokens'];
  if (!isNonNegativeInt(input) || !isNonNegativeInt(output)) return undefined;
  const out: SessionUsageDTO = { input_tokens: input, output_tokens: output };
  if (isNonNegativeInt(usage['cached_tokens'])) out.cached_tokens = usage['cached_tokens'];
  if (isNonNegativeInt(usage['cache_write_tokens'])) out.cache_write_tokens = usage['cache_write_tokens'];
  return out;
}

function parseUsageBucket(raw: unknown): SessionUsageBucketDTO | undefined {
  if (raw === null || typeof raw !== 'object' || Array.isArray(raw)) return undefined;
  const bucket = raw as Record<string, unknown>;
  const steps = bucket['steps'];
  const input = bucket['input_tokens'];
  const output = bucket['output_tokens'];
  const countable = bucket['cache_countable_input_tokens'];
  if (
    !isNonNegativeInt(steps) ||
    !isNonNegativeInt(input) ||
    !isNonNegativeInt(output) ||
    !isNonNegativeInt(countable)
  ) {
    return undefined;
  }
  const out: SessionUsageBucketDTO = {
    steps,
    input_tokens: input,
    output_tokens: output,
    cache_countable_input_tokens: countable,
  };
  if (isNonNegativeInt(bucket['cached_tokens'])) out.cached_tokens = bucket['cached_tokens'];
  if (isNonNegativeInt(bucket['cache_write_tokens'])) out.cache_write_tokens = bucket['cache_write_tokens'];
  return out;
}

function parseUsageBreakdownField(
  payload: Record<string, unknown> | null,
): SessionUsageBreakdownDTO | undefined {
  if (payload === null) return undefined;
  const raw = payload['usage_breakdown'];
  if (raw === null || typeof raw !== 'object' || Array.isArray(raw)) return undefined;
  const record = raw as Record<string, unknown>;
  const chat = parseUsageBucket(record['chat']);
  const compaction = parseUsageBucket(record['compaction']);
  if (chat === undefined || compaction === undefined) return undefined;
  return { chat, compaction };
}

function latestTerminalUsage(
  events: readonly RunEvent[],
): {
  event: RunEvent;
  usage: SessionUsageDTO;
  lastUsage?: SessionUsageDTO;
  lastChatUsage?: SessionUsageDTO;
  usageBreakdown?: SessionUsageBreakdownDTO;
} | undefined {
  for (let index = events.length - 1; index >= 0; index -= 1) {
    const event = events[index]!;
    if (event.kind !== 'terminal') continue;
    const payload = parseJsonObject(event.payloadJson);
    const usage = parseUsageField(payload, 'usage');
    if (usage !== undefined) {
      const lastUsage = parseUsageField(payload, 'last_usage');
      const lastChatUsage = parseUsageField(payload, 'last_chat_usage');
      const usageBreakdown = parseUsageBreakdownField(payload);
      return {
        event,
        usage,
        ...(lastUsage !== undefined ? { lastUsage } : {}),
        ...(lastChatUsage !== undefined ? { lastChatUsage } : {}),
        ...(usageBreakdown !== undefined ? { usageBreakdown } : {}),
      };
    }
  }
  return undefined;
}

function latestCheckpoint(events: readonly RunEvent[]): SessionCheckpointDTO | undefined {
  for (let index = events.length - 1; index >= 0; index -= 1) {
    const event = events[index]!;
    if (event.kind !== 'checkpoint') continue;
    const payload = parseJsonObject(event.payloadJson);
    if (payload === null) continue;
    const before = payload['tokens_before'];
    const after = payload['tokens_after'];
    if (!isNonNegativeInt(before) || !isNonNegativeInt(after)) continue;
    return { tokens_before: before, tokens_after: after, created_at: rfc3339Nano(event.createdAt) };
  }
  return undefined;
}

function cacheHitRatio(usage: SessionUsageDTO): number | null {
  if (usage.cached_tokens === undefined || usage.input_tokens <= 0) return null;
  return usage.cached_tokens / usage.input_tokens;
}

/**
 * Cache hit ratio using only steps that actually reported `cached_tokens`.
 * Zero countable input means the metric is unknown (never a 0% hit rate).
 */
function breakdownCacheHitRatio(breakdown: SessionUsageBreakdownDTO): number | null {
  const buckets = [breakdown.chat, breakdown.compaction];
  let countable = 0;
  let cached = 0;
  for (const bucket of buckets) {
    if (bucket.cache_countable_input_tokens > 0 && bucket.cached_tokens !== undefined) {
      countable += bucket.cache_countable_input_tokens;
      cached += bucket.cached_tokens;
    }
  }
  return countable > 0 ? cached / countable : null;
}

/**
 * Context usage projection. The reading run is the newest run with a terminal
 * provider-usage payload; model window and checkpoint come from that same run.
 */
export function buildSessionContext(
  sessionId: string,
  runsInput: readonly Run[],
  events: readonly RunEvent[],
  snapshots: readonly SnapshotRow[],
): SessionContextDTO {
  const runs = runsInput.slice().sort(compareRuns);
  const eventsByRun = groupEvents(runs, events);
  const snapshotByRun = new Map(snapshots.map((row) => [row.runId, row.snapshotJson]));
  const out: SessionContextDTO = {
    session_id: sessionId,
    measured: false,
    used: 0,
    budget: 0,
    remaining: 0,
    cache_hit_ratio: null,
  };

  let readingRun: Run | undefined;
  let reading: ReturnType<typeof latestTerminalUsage>;
  for (let index = runs.length - 1; index >= 0; index -= 1) {
    const run = runs[index]!;
    const found = latestTerminalUsage(eventsByRun.get(run.id) ?? []);
    if (found !== undefined) {
      readingRun = run;
      reading = found;
      break;
    }
  }
  const provenanceRun = readingRun ?? runs[runs.length - 1];
  if (provenanceRun === undefined) return out;
  out.run_id = provenanceRun.id;
  const model = parseSnapshotModel(snapshotByRun.get(provenanceRun.id) ?? '');
  if (model !== undefined) out.model = model;
  if (readingRun === undefined || reading === undefined) return out;

  out.usage = reading.usage;
  const windowSize = model?.context_window ?? 0;
  if (windowSize <= 0) return out;
  const runEvents = eventsByRun.get(readingRun.id) ?? [];
  const checkpoint = latestCheckpoint(runEvents);
  if (checkpoint !== undefined) out.checkpoint = checkpoint;

  // The newest confirmed compression candidate is the most recent evidence
  // for the window occupancy: its estimate beats the run's accumulated input
  // (including the no-business-tool case, where compaction model calls add to
  // that total). A newer normal model call in a later run is selected above by
  // walking runs newest-first.
  if (checkpoint !== undefined) {
    out.measured = true;
    out.source = 'estimate';
    out.budget = windowSize;
    out.used = checkpoint.tokens_after;
    out.remaining = Math.max(0, windowSize - checkpoint.tokens_after);
    out.cache_hit_ratio = cacheHitRatio(reading.lastChatUsage ?? reading.lastUsage ?? reading.usage);
    return out;
  }

  // No newer compression: prefer the latest actual normal-model input. This is
  // distinct from `last_usage`, which may be the usage of a compaction summary
  // call (one candidate can issue more than one such call).
  if (reading.lastChatUsage !== undefined && reading.lastChatUsage.input_tokens > 0) {
    out.measured = true;
    out.source = 'provider';
    out.budget = windowSize;
    out.used = reading.lastChatUsage.input_tokens;
    out.remaining = Math.max(0, windowSize - reading.lastChatUsage.input_tokens);
    out.cache_hit_ratio = cacheHitRatio(reading.lastChatUsage);
    return out;
  }

  const toolActivity = runEvents.some((event) => event.kind === 'tool_call' || event.kind === 'tool_result');
  // Legacy runs (no last_chat_usage): keep the original single-request and
  // last-usage projections; they cannot be distinguished more precisely.
  if (!toolActivity && reading.usage.input_tokens > 0) {
    out.measured = true;
    out.source = 'provider';
    out.budget = windowSize;
    out.used = reading.usage.input_tokens;
    out.remaining = Math.max(0, windowSize - reading.usage.input_tokens);
    out.cache_hit_ratio = cacheHitRatio(reading.usage);
    return out;
  }
  if (reading.lastUsage !== undefined && reading.lastUsage.input_tokens > 0) {
    out.measured = true;
    out.source = 'provider';
    out.budget = windowSize;
    out.used = reading.lastUsage.input_tokens;
    out.remaining = Math.max(0, windowSize - reading.lastUsage.input_tokens);
    out.cache_hit_ratio = cacheHitRatio(reading.lastUsage);
  }
  return out;
}

/**
 * Trace projection: one row per run with terminal provider usage, newest run
 * first. `stats.requests` counts those measured runs, not individual model
 * steps (step-level usage is not persisted).
 */
export function buildSessionTrace(
  sessionId: string,
  runsInput: readonly Run[],
  events: readonly RunEvent[],
  snapshots: readonly SnapshotRow[],
): SessionTraceDTO {
  const runs = runsInput.slice().sort(compareRuns);
  const eventsByRun = groupEvents(runs, events);
  const snapshotByRun = new Map(snapshots.map((row) => [row.runId, row.snapshotJson]));
  const rows: SessionTraceRowDTO[] = [];
  const statsBreakdown: SessionUsageBreakdownDTO = {
    chat: { steps: 0, input_tokens: 0, output_tokens: 0, cache_countable_input_tokens: 0 },
    compaction: { steps: 0, input_tokens: 0, output_tokens: 0, cache_countable_input_tokens: 0 },
  };
  let hasBreakdown = false;

  for (let index = runs.length - 1; index >= 0; index -= 1) {
    const run = runs[index]!;
    const found = latestTerminalUsage(eventsByRun.get(run.id) ?? []);
    if (found === undefined) continue;
    const snapshotModel = parseSnapshotModel(snapshotByRun.get(run.id) ?? '');
    const modelId = run.model.trim() !== '' ? run.model : (snapshotModel?.id ?? '');
    const row: SessionTraceRowDTO = {
      id: `run:${run.id}`,
      run_id: run.id,
      model_id: modelId,
      used: found.usage.input_tokens,
      input_tokens: found.usage.input_tokens,
      output_tokens: found.usage.output_tokens,
      cache_hit_ratio:
        found.usageBreakdown !== undefined
          ? breakdownCacheHitRatio(found.usageBreakdown)
          : cacheHitRatio(found.usage),
      at: rfc3339Nano(found.event.createdAt),
      phase: 'after',
    };
    if (found.usage.cached_tokens !== undefined) row.cached_tokens = found.usage.cached_tokens;
    if (found.usage.cache_write_tokens !== undefined) row.cache_write_tokens = found.usage.cache_write_tokens;
    if (found.usageBreakdown !== undefined) {
      row.usage_breakdown = found.usageBreakdown;
      hasBreakdown = true;
      for (const purpose of ['chat', 'compaction'] as const) {
        const source = found.usageBreakdown[purpose];
        const target = statsBreakdown[purpose];
        target.steps += source.steps;
        target.input_tokens += source.input_tokens;
        target.output_tokens += source.output_tokens;
        target.cache_countable_input_tokens += source.cache_countable_input_tokens;
        if (source.cached_tokens !== undefined) {
          target.cached_tokens = (target.cached_tokens ?? 0) + source.cached_tokens;
        }
        if (source.cache_write_tokens !== undefined) {
          target.cache_write_tokens = (target.cache_write_tokens ?? 0) + source.cache_write_tokens;
        }
      }
    }
    rows.push(row);
  }

  let totalUsed = 0;
  let cachedInput = 0;
  let cachedTokens = 0;
  let breakdownCountableInput = 0;
  let breakdownCachedTokens = 0;
  for (const row of rows) {
    totalUsed += row.used;
    if (row.usage_breakdown !== undefined) {
      // New rows use the per-step reported denominator, never the run total.
      for (const bucket of [row.usage_breakdown.chat, row.usage_breakdown.compaction]) {
        if (bucket.cache_countable_input_tokens > 0 && bucket.cached_tokens !== undefined) {
          breakdownCountableInput += bucket.cache_countable_input_tokens;
          breakdownCachedTokens += bucket.cached_tokens;
        }
      }
    } else if (row.cached_tokens !== undefined && row.input_tokens > 0) {
      // Legacy rows only have the run aggregate; keep the old projection.
      cachedInput += row.input_tokens;
      cachedTokens += row.cached_tokens;
    }
  }
  const stats: SessionTraceStatsDTO = {
    requests: rows.length,
    total_used: totalUsed,
    cache_hit_ratio: hasBreakdown
      ? breakdownCountableInput > 0
        ? breakdownCachedTokens / breakdownCountableInput
        : null
      : cachedInput > 0
        ? cachedTokens / cachedInput
        : null,
  };
  if (hasBreakdown) stats.usage_breakdown = statsBreakdown;
  const newest = rows[0];
  if (newest !== undefined) {
    stats.recent_input_tokens = newest.input_tokens;
    stats.recent_cache_hit_ratio = newest.cache_hit_ratio;
  }
  return { session_id: sessionId, scope: 'run_total', rows, stats };
}
