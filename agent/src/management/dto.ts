/**
 * Public management DTO projections matching the retired Go HTTP surface
 * (`capability/agent/api/dto` + `surface/http/handler.go`/`ops.go`).
 *
 * Field names, omission rules and value shapes are kept identical:
 *  - timestamps are UTC RFC3339Nano strings (trailing fractional zeros trimmed,
 *    same as Go `time.Time.MarshalJSON`);
 *  - a Run never embeds events or control-lease state;
 *  - ApprovalView never carries credentials; the internal approval binding is
 *    the only place with binding fields and still never carries credentials.
 */
import type {
  Approval,
  ApprovalView,
  Message,
  Queue,
  Run,
  RunEvent,
  Session,
} from '../store/index.js';

export interface ScopeRefDTO {
  type: string;
  id: string;
}

export interface RunErrorDTO {
  code: string;
  message: string;
  retryable: boolean;
}

export interface ApprovalViewDTO {
  id: string;
  run_id: string;
  tool_name: string;
  call_id: string;
  status: string;
  summary?: string;
  requested_at: string;
  decided_at?: string;
}

export interface RunDTO {
  id: string;
  session_id: string;
  /** The user message this run was dispatched for (agent_runs.message_id). */
  message_id: string;
  scope: ScopeRefDTO;
  status: string;
  model?: string;
  skill_ids?: string[];
  budget_microcredits?: number;
  latest_seq: number;
  event_count: number;
  cleanup_pending: boolean;
  approval?: ApprovalViewDTO;
  error?: RunErrorDTO;
  created_at: string;
  updated_at: string;
  started_at?: string;
  completed_at?: string;
}

export interface RunPageDTO {
  runs: RunDTO[];
  next_cursor?: string;
}

export interface RunDetailDTO {
  run: RunDTO;
  approvals: ApprovalViewDTO[];
}

export interface SessionDTO {
  id: string;
  scope: ScopeRefDTO;
  definition_id: string;
  definition_version: number;
  title: string;
  status: string;
  active_run_id?: string;
  latest_run_id?: string;
  queue_depth: number;
  created_at: string;
  updated_at: string;
  archived_at?: string;
  deleted_at?: string;
}

export interface SessionPageDTO {
  sessions: SessionDTO[];
  next_cursor?: string;
}

export interface QueuedMessageDTO {
  id: string;
  session_id: string;
  text: string;
  status: string;
  mode?: string;
  revision: number;
  created_at: string;
}

export interface QueueDTO {
  session_id: string;
  paused: boolean;
  revision: number;
  active_run_id?: string;
  active_run_message_id?: string;
  items: QueuedMessageDTO[];
}

export interface WithdrawResultDTO {
  queue: QueueDTO;
}

export interface SendResultDTO {
  session_id: string;
  message_id: string;
  revision: number;
  replayed: boolean;
  run_id?: string;
}

export interface DeleteResultDTO {
  session_id: string;
  deleted: boolean;
  cleanup_pending: boolean;
}

export interface CancelResultDTO {
  run_id: string;
  status: string;
}

export interface EventDTO {
  seq: number;
  run_id: string;
  kind: string;
  at: string;
  run?: RunDTO;
  text?: string;
  call_id?: string;
  name?: string;
  status?: string;
  approval?: ApprovalViewDTO;
}

// ---------------------------------------------------------------------------
// Session read projections (B17): transcript, context usage and trace.
// Derived only from the owner-scoped store rows; internal run events, approval
// credentials and session delegation material are never projected.
// ---------------------------------------------------------------------------

/** One tool call inside a stored assistant turn, derived from public run events. */
export interface SessionMessageToolCallDTO {
  id: string;
  call_id?: string;
  name: string;
  call_text?: string;
  /** Present when a `tool_result` event was recorded; may be an empty raw status. */
  result_status?: string;
  result_text?: string;
}

/**
 * One conversation message. User messages come from `agent_messages`; assistant
 * messages are rebuilt per run from public events (`text_delta`, `tool_call`,
 * `tool_result`, `terminal`). A run that produced no text/tools/error yields
 * no assistant message.
 */
export interface SessionMessageDTO {
  id: string;
  session_id: string;
  kind: 'user' | 'assistant';
  author: 'user' | 'agent';
  text: string;
  created_at: string;
  /** User messages: stored message status (`queued` | `claimed` | `completed`). */
  status?: string;
  /** User messages: model and reasoning level submitted with this message, when recorded. */
  model_id?: string;
  reasoning_level?: string;
  /** Assistant messages: owning run id and raw run status. */
  run_id?: string;
  run_status?: string;
  /** Assistant messages: persisted run start/completion times when available. */
  started_at?: string;
  completed_at?: string;
  error?: RunErrorDTO;
  tool_calls?: SessionMessageToolCallDTO[];
  /**
   * Public compaction progress reconstructed only from allowed `status`
   * events. Never carries a summary or internal prompt.
   */
  compaction?: SessionMessageCompactionDTO;
}

export interface SessionMessageCompactionDTO {
  status: 'running' | 'done' | 'failed' | 'cancelled';
}

export interface SessionMessagePageDTO {
  messages: SessionMessageDTO[];
  next_cursor?: string;
}

export interface SessionContextModelDTO {
  id: string;
  context_window: number;
  max_output_tokens: number;
}

export interface SessionUsageDTO {
  input_tokens: number;
  output_tokens: number;
  cached_tokens?: number;
  cache_write_tokens?: number;
}

/** One purpose's share of a run's completed model calls. */
export interface SessionUsageBucketDTO {
  steps: number;
  input_tokens: number;
  output_tokens: number;
  cached_tokens?: number;
  cache_write_tokens?: number;
  /**
   * Input tokens of steps whose provider reported `cached_tokens` (an explicit
   * zero counts as reported). Zero means there is no valid cache-hit
   * denominator; it is not a 0% hit rate.
   */
  cache_countable_input_tokens: number;
}

/** Usage split by purpose; absent for runs that predate per-purpose accounting. */
export interface SessionUsageBreakdownDTO {
  chat: SessionUsageBucketDTO;
  compaction: SessionUsageBucketDTO;
}

export interface SessionCheckpointDTO {
  tokens_before: number;
  tokens_after: number;
  created_at: string;
}

/**
 * Context usage projection over persisted run data. `measured` is true when a
 * usable reading exists and `source` says what kind of reading it is:
 *  - `source: 'provider'`: the latest normal (non-compaction) model call's
 *    actual input tokens (`last_chat_usage.input_tokens`); for older runs
 *    without that field, a single-request run's total input tokens;
 *  - `source: 'estimate'`: the newest confirmed checkpoint's `tokens_after`,
 *    which takes precedence over accumulated provider input after compaction.
 * Otherwise the empty/unmeasured shape is returned while `usage` may still
 * carry the run's accumulated provider totals for transparency.
 */
export interface SessionContextDTO {
  session_id: string;
  measured: boolean;
  used: number;
  budget: number;
  remaining: number;
  cache_hit_ratio: number | null;
  source?: 'provider' | 'estimate';
  run_id?: string;
  model?: SessionContextModelDTO;
  usage?: SessionUsageDTO;
  checkpoint?: SessionCheckpointDTO;
}

/**
 * One trace row per run that recorded terminal provider usage. Rows are run
 * aggregates (`scope: 'run_total'`), not per-step requests: step/phase-before,
 * request ids, prompt split and byte sizes are not persisted anywhere and are
 * therefore absent instead of fabricated zeros.
 */
export interface SessionTraceRowDTO {
  id: string;
  run_id: string;
  model_id: string;
  used: number;
  input_tokens: number;
  output_tokens: number;
  cached_tokens?: number;
  cache_write_tokens?: number;
  cache_hit_ratio: number | null;
  /**
   * Present only for runs that persisted per-purpose usage. `cache_hit_ratio`
   * then uses the reported (countable) input as its denominator; a zero
   * countable input leaves the ratio null instead of inventing 0%.
   */
  usage_breakdown?: SessionUsageBreakdownDTO;
  at: string;
  phase: 'after';
}

export interface SessionTraceStatsDTO {
  requests: number;
  total_used: number;
  cache_hit_ratio: number | null;
  recent_input_tokens?: number;
  recent_cache_hit_ratio?: number | null;
  /** Sum over rows with per-purpose accounting (absent for legacy sessions). */
  usage_breakdown?: SessionUsageBreakdownDTO;
}

export interface SessionTraceDTO {
  session_id: string;
  scope: 'run_total';
  rows: SessionTraceRowDTO[];
  stats: SessionTraceStatsDTO;
}

/** Internal gateway-only projection read from `GET /internal/agent/approvals/{id}`. */
export interface ApprovalBindingDTO {
  id: string;
  owner_user_id: string;
  run_id: string;
  operation_id: string;
  target: ScopeRefDTO;
  definition_id: string;
  definition_version: number;
  tool_name: string;
  tool_version: number;
  call_digest: string;
  status: string;
  expires_at: string;
  summary: string;
}

const RFC3339_RE = /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d+))?(Z|[+-]\d{2}:\d{2})$/;

/** Format a stored timestamp the way Go `time.Time.MarshalJSON` (RFC3339Nano) does. */
export function rfc3339Nano(value: string): string {
  const match = RFC3339_RE.exec(value);
  if (!match) return value;
  const base = match[1]!;
  const fraction = match[2];
  const zone = match[3]!;
  if (!fraction) return `${base}${zone}`;
  const trimmed = fraction.replace(/0+$/, '');
  return trimmed === '' ? `${base}${zone}` : `${base}.${trimmed}${zone}`;
}

function optionalRfc(value: string | null | undefined): string | undefined {
  return value === null || value === undefined || value === '' ? undefined : rfc3339Nano(value);
}

function parseSkillIds(skillIdsJson: string): string[] | undefined {
  if (skillIdsJson.trim() === '') return undefined;
  let parsed: unknown;
  try {
    parsed = JSON.parse(skillIdsJson);
  } catch {
    return undefined;
  }
  if (!Array.isArray(parsed)) return undefined;
  if (!parsed.every((item) => typeof item === 'string')) return undefined;
  return parsed as string[];
}

/** `dto.Run` projection from `handler.go` `runDTO`: no events, no lease state. */
export function runDTO(run: Run): RunDTO {
  const out = {
    id: run.id,
    session_id: run.sessionId,
    message_id: run.messageId,
    scope: { type: run.scopeType, id: run.scopeId } as ScopeRefDTO,
    status: run.status as string,
  } as RunDTO;
  if (run.model !== '') out.model = run.model;
  if (run.skillIdsJson !== '' && run.skillIdsJson !== '[]') {
    const skills = parseSkillIds(run.skillIdsJson);
    if (skills && skills.length > 0) out.skill_ids = skills;
  }
  if (run.budgetMicrocredits !== 0) out.budget_microcredits = run.budgetMicrocredits;
  out.latest_seq = run.latestSeq;
  out.event_count = run.eventCount;
  out.cleanup_pending = run.cleanupPending;
  if (run.errorCode !== '' || run.errorMessage !== '') {
    out.error = { code: run.errorCode, message: run.errorMessage, retryable: run.errorRetryable };
  }
  out.created_at = rfc3339Nano(run.createdAt);
  out.updated_at = rfc3339Nano(run.updatedAt);
  const startedAt = optionalRfc(run.startedAt);
  if (startedAt !== undefined) out.started_at = startedAt;
  const completedAt = optionalRfc(run.completedAt);
  if (completedAt !== undefined) out.completed_at = completedAt;
  return out;
}

/** `dto.ApprovalView` projection from `handler.go` `approvalView`. */
export function approvalViewDTO(approval: ApprovalView): ApprovalViewDTO {
  const out = {
    id: approval.id,
    run_id: approval.runId,
    tool_name: approval.toolName,
    call_id: approval.operationId,
    status: approval.status as string,
  } as ApprovalViewDTO;
  if (approval.summary !== '') out.summary = approval.summary;
  out.requested_at = rfc3339Nano(approval.requestedAt);
  const decidedAt = optionalRfc(approval.decidedAt);
  if (decidedAt !== undefined) out.decided_at = decidedAt;
  return out;
}

/** `dto.Session` projection from `ops.go` `sessionDTO` (queue depth is always 0 here). */
export function sessionDTO(session: Session): SessionDTO {
  const out = {
    id: session.id,
    scope: { type: session.scopeType, id: session.scopeId } as ScopeRefDTO,
    definition_id: session.definitionId,
    definition_version: session.definitionVersion,
    title: session.title,
    status: session.status,
  } as SessionDTO;
  out.queue_depth = 0;
  out.created_at = rfc3339Nano(session.createdAt);
  out.updated_at = rfc3339Nano(session.updatedAt);
  const archivedAt = optionalRfc(session.archivedAt);
  if (archivedAt !== undefined) out.archived_at = archivedAt;
  const deletedAt = optionalRfc(session.deletedAt);
  if (deletedAt !== undefined) out.deleted_at = deletedAt;
  return out;
}

/** `dto.SessionPage` projection for Sessions.List. */
export function sessionPageDTO(sessions: Session[], nextCursor: string): SessionPageDTO {
  const out: SessionPageDTO = { sessions: sessions.map(sessionDTO) };
  if (nextCursor !== '') out.next_cursor = nextCursor;
  return out;
}

/** `dto.RunPage` projection for Sessions.History. */
export function runPageDTO(runs: Run[], nextCursor: string): RunPageDTO {
  const out: RunPageDTO = { runs: runs.map(runDTO) };
  if (nextCursor !== '') out.next_cursor = nextCursor;
  return out;
}

/** `dto.QueuedMessage` projection from `ops.go` `messageDTO`. */
export function messageDTO(message: Message): QueuedMessageDTO {
  const out = {
    id: message.id,
    session_id: message.sessionId,
    text: message.text,
    status: message.status,
  } as QueuedMessageDTO;
  if (message.mode !== '') out.mode = message.mode;
  out.revision = message.revision;
  out.created_at = rfc3339Nano(message.createdAt);
  return out;
}

/** `dto.Queue` projection from `ops.go` `queueDTO`. */
export function queueDTO(
  queue: Queue,
  messages: readonly Message[],
  activeRunMessageId?: string,
): QueueDTO {
  const out = {
    session_id: queue.sessionId,
    paused: queue.paused,
    revision: queue.revision,
  } as QueueDTO;
  if (queue.activeRunId !== '') {
    out.active_run_id = queue.activeRunId;
    if (activeRunMessageId && activeRunMessageId !== '') {
      out.active_run_message_id = activeRunMessageId;
    }
  }
  out.items = messages.map(messageDTO);
  return out;
}

export function withdrawResultDTO(queue: QueueDTO): WithdrawResultDTO {
  return { queue };
}

export function sendResultDTO(out: {
  sessionId: string;
  messageId: string;
  revision: number;
  replayed: boolean;
}): SendResultDTO {
  // The legacy handler's SendResult never carries run_id (no Run is created on
  // send; first send and continuations are queued).
  return {
    session_id: out.sessionId,
    message_id: out.messageId,
    revision: out.revision,
    replayed: out.replayed,
  };
}

export function deleteResultDTO(sessionId: string, cleanupPending: boolean): DeleteResultDTO {
  return { session_id: sessionId, deleted: true, cleanup_pending: cleanupPending };
}

export function cancelResultDTO(runId: string, status: string): CancelResultDTO {
  return { run_id: runId, status };
}

/**
 * `dto.Event` projection from `ops.go` `eventDTO`: text falls back
 * `text -> final_text -> message`; call_id/name/status are carried when present.
 * A payload that is not an object (or has a wrong-typed known field) yields no
 * extracted fields, mirroring the Go `json.Unmarshal(...) == nil` guard.
 */
export function eventDTO(event: RunEvent, run?: Run): EventDTO {
  const out: EventDTO = {
    seq: event.seq,
    run_id: event.runId,
    kind: event.kind,
    at: rfc3339Nano(event.createdAt),
  };
  if (run !== undefined) out.run = runDTO(run);
  let payload: Record<string, unknown> | null = null;
  try {
    const parsed: unknown = JSON.parse(event.payloadJson);
    if (parsed !== null && typeof parsed === 'object' && !Array.isArray(parsed)) {
      payload = parsed as Record<string, unknown>;
    }
  } catch {
    payload = null;
  }
  if (payload !== null) {
    const fields = ['text', 'final_text', 'message', 'call_id', 'name', 'status'] as const;
    let valid = true;
    const strings: Record<string, string> = {};
    for (const field of fields) {
      const value = payload[field];
      if (value === undefined || value === null) strings[field] = '';
      else if (typeof value === 'string') strings[field] = value;
      else {
        valid = false;
        break;
      }
    }
    if (valid) {
      let text = strings['text'] ?? '';
      if (text === '') text = strings['final_text'] ?? '';
      if (text === '') text = strings['message'] ?? '';
      if (text !== '') out.text = text;
      const callId = strings['call_id'] ?? '';
      if (callId !== '') out.call_id = callId;
      const name = strings['name'] ?? '';
      if (name !== '') out.name = name;
      const status = strings['status'] ?? '';
      if (status !== '') out.status = status;
    }
  }
  return out;
}

/** Direct binding object expected by B04 `GET /internal/agent/approvals/{id}`. */
export function approvalBindingDTO(approval: Approval): ApprovalBindingDTO {
  return {
    id: approval.id,
    owner_user_id: approval.ownerUserId,
    run_id: approval.runId,
    operation_id: approval.operationId,
    target: { type: approval.targetKind, id: approval.targetId },
    definition_id: approval.definitionId,
    definition_version: approval.definitionVersion,
    tool_name: approval.toolName,
    tool_version: approval.toolVersion,
    call_digest: approval.callDigest,
    status: approval.status,
    expires_at: rfc3339Nano(approval.expiresAt),
    summary: approval.summary,
  };
}
