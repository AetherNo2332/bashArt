/**
 * Private Node management HTTP surface (B02 §2/§4, B01 §2).
 *
 * Framework-free: `createManagementHandler({store, config})` returns
 * `{handle(req,res), createServer()}`; B08/B10 mount it on the loopback/private
 * listener, and `createManagementServer({store, config})` is a convenience
 * `http.createServer` factory for standalone tests and the server entry.
 *
 * Routes (identical methods/paths/statuses/bodies to the retired Go handler):
 *   POST   /agent/conversations/messages
 *   GET    /agent/sessions/{sid}/queue
 *   GET    /agent/sessions/{sid}/events              (SSE: queue + active-run state)
 *   POST   /agent/sessions/{sid}/queue
 *   PATCH  /agent/sessions/{sid}/queue
 *   PATCH  /agent/sessions/{sid}/messages/{mid}
 *   DELETE /agent/sessions/{sid}/messages/{mid}
 *   POST   /agent/sessions/{sid}/messages/{mid}/withdraw
 *   POST   /agent/sessions/{sid}/archive
 *   DELETE /agent/sessions/{sid}
 *   GET    /agent/sessions                         (Sessions.List, scope-filtered keyset page)
 *   GET    /agent/sessions/{sid}                   (Sessions.Get)
 *   GET    /agent/sessions/{sid}/history           (Sessions.History, keyset page of runs)
 *   GET    /agent/sessions/{sid}/messages          (session transcript, keyset page of messages)
 *   GET    /agent/sessions/{sid}/context           (context usage projection)
 *   GET    /agent/sessions/{sid}/trace             (run-aggregate trace projection)
 *   PATCH  /agent/sessions/{sid}                   (Sessions.Rename, body {"title":"..."})
 *   GET    /agent/sessions/{sid}/runs
 *   GET    /agent/runs/{rid}
 *   POST   /agent/runs/{rid}/cancel
 *   GET    /agent/runs/{rid}/events                (SSE)
 *   POST   /agent/approvals/{aid}/decide
 *   GET    /internal/agent/approvals/{aid}         (gateway-only introspection)
 *
 * Public `/agent/*` errors keep the legacy `{"error":"<reason>"}` shape; the
 * gateway-only internal introspection route uses the B02 platform error
 * envelope. Approval credentials and delegation tokens are never serialized
 * into a response.
 */
import { createServer, type IncomingMessage, type Server, type ServerResponse } from 'node:http';
import { AgentAuthError, authenticateGatewayRequest, type GatewayAuth } from '../auth/tokens.js';
import { AgentStoreError } from '../store/index.js';
import {
  resolveManagementConfig,
  type ManagementConfig,
  type ManagementHandlerOptions,
  type ResolvedManagementConfig,
} from './config.js';
import {
  deleteResultDTO,
  type ApprovalBindingDTO,
  type ApprovalViewDTO,
  type CancelResultDTO,
  type QueuedMessageDTO,
  type RunDTO,
  type SendResultDTO,
  type SessionDTO,
} from './dto.js';
import { httpStatusForError } from './errors.js';
import { createManagementService, ManagementService } from './service.js';
import { parseAfterCursor, streamRunEvents, streamSessionEvents, type SessionEventsHub } from './sse.js';
import {
  MAX_LARGE_BODY_BYTES,
  MAX_SMALL_BODY_BYTES,
  WireDecodeError,
  parseFirstJsonObject,
  parseFirstJsonValue,
  readOptionalBoolField,
  readOptionalInt64Field,
  readRequestBody,
  readScopeField,
  readSelectionsField,
  readStringArrayField,
  readStringField,
  type BodyReadResult,
  type JsonScope,
  type JsonSelection,
} from './wire.js';

export type RouteMatch =
  | { kind: 'send' }
  | { kind: 'decide'; approvalId: string }
  | { kind: 'cancel'; runId: string }
  | { kind: 'events'; runId: string }
  | { kind: 'getRun'; runId: string }
  | { kind: 'listSessionRuns'; sessionId: string }
  | { kind: 'getQueue'; sessionId: string }
  | { kind: 'sessionEvents'; sessionId: string }
  | { kind: 'updateQueue'; sessionId: string }
  | { kind: 'editMessage'; sessionId: string; messageId: string }
  | { kind: 'withdrawMessage'; sessionId: string; messageId: string }
  | { kind: 'listSessions' }
  | { kind: 'getSession'; sessionId: string }
  | { kind: 'sessionHistory'; sessionId: string }
  | { kind: 'listSessionMessages'; sessionId: string }
  | { kind: 'getSessionContext'; sessionId: string }
  | { kind: 'getSessionTrace'; sessionId: string }
  | { kind: 'renameSession'; sessionId: string }
  | { kind: 'archiveSession'; sessionId: string }
  | { kind: 'deleteSession'; sessionId: string }
  | { kind: 'methodNotAllowed' }
  | { kind: 'notFound' };

export interface ManagementHandler {
  /** Handle one Node `http` request/response pair. Never rejects. */
  handle(req: IncomingMessage, res: ServerResponse): Promise<void>;
  /** Convenience `http.createServer` with this handler mounted. */
  createServer(): Server;
}

/** Go handler style `TrimSuffix(TrimPrefix(path, prefix), suffix)`. */
function trimRouteSuffix(rest: string, suffix: string): string {
  return rest.endsWith(suffix) ? rest.slice(0, rest.length - suffix.length) : rest;
}

function matchSessionRoutes(method: string, rest: string): RouteMatch {
  const parts = rest.split('/');
  const sessionId = parts[0] ?? '';
  if (sessionId.trim() === '') return { kind: 'notFound' };

  if (parts.length === 1) {
    if (method === 'GET') return { kind: 'getSession', sessionId };
    if (method === 'PATCH') return { kind: 'renameSession', sessionId };
    if (method === 'DELETE') return { kind: 'deleteSession', sessionId };
    return { kind: 'methodNotAllowed' };
  }
  if (parts.length === 2 && parts[1] === 'history') {
    if (method === 'GET') return { kind: 'sessionHistory', sessionId };
    return { kind: 'methodNotAllowed' };
  }
  if (parts.length === 2 && parts[1] === 'messages') {
    if (method === 'GET') return { kind: 'listSessionMessages', sessionId };
    return { kind: 'methodNotAllowed' };
  }
  if (parts.length === 2 && parts[1] === 'context') {
    if (method === 'GET') return { kind: 'getSessionContext', sessionId };
    return { kind: 'methodNotAllowed' };
  }
  if (parts.length === 2 && parts[1] === 'trace') {
    if (method === 'GET') return { kind: 'getSessionTrace', sessionId };
    return { kind: 'methodNotAllowed' };
  }
  if (parts.length === 2 && parts[1] === 'queue') {
    if (method === 'GET') return { kind: 'getQueue', sessionId };
    if (method === 'POST' || method === 'PATCH') return { kind: 'updateQueue', sessionId };
    return { kind: 'methodNotAllowed' };
  }
  if (parts.length === 2 && parts[1] === 'events') {
    if (method === 'GET') return { kind: 'sessionEvents', sessionId };
    return { kind: 'methodNotAllowed' };
  }
  if (parts.length === 2 && parts[1] === 'archive' && method === 'POST') {
    return { kind: 'archiveSession', sessionId };
  }
  const messageId = parts[2] ?? '';
  if (parts.length === 3 && parts[1] === 'messages' && messageId.trim() !== '') {
    if (method === 'PATCH') return { kind: 'editMessage', sessionId, messageId };
    if (method === 'DELETE') return { kind: 'withdrawMessage', sessionId, messageId };
    return { kind: 'methodNotAllowed' };
  }
  if (parts.length === 4 && parts[1] === 'messages' && parts[3] === 'withdraw' && method === 'POST') {
    return { kind: 'withdrawMessage', sessionId, messageId };
  }
  return { kind: 'notFound' };
}

/**
 * Pure route matcher mirroring the retired `Handler.ServeHTTP` branch order
 * (including its 404-vs-405 choices and the `TrimSuffix(TrimPrefix(...))`
 * extraction of ids). `path` is the percent-decoded URL path.
 */
export function matchPublicRoute(method: string, path: string): RouteMatch {
  if (method === 'POST' && path === '/agent/conversations/messages') return { kind: 'send' };
  if (method === 'GET' && path === '/agent/sessions') return { kind: 'listSessions' };

  const approvalPrefix = '/agent/approvals/';
  if (method === 'POST' && path.startsWith(approvalPrefix) && path.endsWith('/decide')) {
    const approvalId = trimRouteSuffix(path.slice(approvalPrefix.length), '/decide');
    if (approvalId === '' || approvalId.includes('/')) return { kind: 'notFound' };
    return { kind: 'decide', approvalId };
  }

  const runsPrefix = '/agent/runs/';
  if (method === 'POST' && path.startsWith(runsPrefix) && path.endsWith('/cancel')) {
    const runId = trimRouteSuffix(path.slice(runsPrefix.length), '/cancel');
    if (runId === '' || runId.includes('/')) return { kind: 'notFound' };
    return { kind: 'cancel', runId };
  }
  if (method === 'GET' && path.startsWith(runsPrefix) && path.endsWith('/events')) {
    const runId = trimRouteSuffix(path.slice(runsPrefix.length), '/events');
    if (runId === '' || runId.includes('/')) return { kind: 'notFound' };
    return { kind: 'events', runId };
  }
  if (method === 'GET' && path.startsWith(runsPrefix)) {
    const runId = path.slice(runsPrefix.length);
    if (runId === '' || runId.includes('/')) return { kind: 'notFound' };
    return { kind: 'getRun', runId };
  }

  const sessionsPrefix = '/agent/sessions/';
  if (method === 'GET' && path.startsWith(sessionsPrefix) && path.endsWith('/runs')) {
    const sessionId = trimRouteSuffix(path.slice(sessionsPrefix.length), '/runs');
    if (sessionId === '' || sessionId.includes('/')) return { kind: 'notFound' };
    return { kind: 'listSessionRuns', sessionId };
  }
  if (path.startsWith(sessionsPrefix)) return matchSessionRoutes(method, path.slice(sessionsPrefix.length));
  return { kind: 'notFound' };
}

function writeJson(res: ServerResponse, status: number, payload: unknown): void {
  if (res.headersSent) {
    if (!res.writableEnded && !res.destroyed) res.end();
    return;
  }
  // Legacy Go `json.Encoder.Encode` emits a trailing newline.
  const body = `${JSON.stringify(payload)}\n`;
  res.writeHead(status, { 'Content-Type': 'application/json' });
  res.end(body);
}

/** Legacy public `{"error":"<reason>"}` body. */
function writePublicError(res: ServerResponse, status: number, reason: string): void {
  writeJson(res, status, { error: reason });
}

/** Frozen B02 platform error envelope (gateway-only internal route). */
function writePlatformError(res: ServerResponse, status: number, code: string, message: string, retryable = false): void {
  writeJson(res, status, { error: { code, message, retryable } });
}

function writeAuthError(res: ServerResponse, error: AgentAuthError, internalPath: boolean): void {
  if (internalPath) {
    const message =
      error.status === 426 ? 'agent worker contract version is not supported' : 'request authentication failed';
    writePlatformError(res, error.status, error.platformCode, message);
  } else {
    writePublicError(res, error.status, error.publicError);
  }
}

function headerValue(req: IncomingMessage, name: string): string {
  const value = req.headers[name.toLowerCase()];
  if (value === undefined) return '';
  return Array.isArray(value) ? value.join(', ') : value;
}

type RevisionDecode =
  | { ok: true; revision: number }
  | { ok: false; reason: 'revision_mismatch' | 'invalid_revision' | 'revision_required' };

/** `decodeRevision` from the legacy handler (revision vs expected_revision aliases). */
export function decodeRevision(
  revision: number | undefined,
  expectedRevision: number | undefined,
): RevisionDecode {
  if (revision !== undefined && expectedRevision !== undefined && revision !== expectedRevision) {
    return { ok: false, reason: 'revision_mismatch' };
  }
  if (revision !== undefined) {
    if (revision < 0) return { ok: false, reason: 'invalid_revision' };
    return { ok: true, revision };
  }
  if (expectedRevision !== undefined) {
    if (expectedRevision < 0) return { ok: false, reason: 'invalid_revision' };
    return { ok: true, revision: expectedRevision };
  }
  return { ok: false, reason: 'revision_required' };
}

interface SendWire {
  scope: JsonScope;
  sessionId: string;
  idempotencyKey: string;
  text: string;
  selections: JsonSelection[];
  modelId: string;
  reasoningLevel: string;
  skillIds: string[];
  budgetMicrocredits: number;
  queueMode: string;
}

interface HandlerContext {
  service: ManagementService;
  config: ResolvedManagementConfig;
  sessionEvents?: SessionEventsHub;
}

function parseJsonBody<T>(body: BodyReadResult, parse: (text: string) => T): T | 'invalid_json' {
  if (!body.ok) return 'invalid_json';
  try {
    return parse(body.text);
  } catch (error) {
    if (error instanceof WireDecodeError) return 'invalid_json';
    throw error;
  }
}

async function handleSend(ctx: HandlerContext, req: IncomingMessage, res: ServerResponse, auth: GatewayAuth): Promise<void> {
  const body = await readRequestBody(req, MAX_LARGE_BODY_BYTES);
  const wire = parseJsonBody(body, (text): SendWire => {
    const obj = parseFirstJsonObject(text);
    return {
      scope: readScopeField(obj, 'scope'),
      sessionId: readStringField(obj, 'session_id'),
      idempotencyKey: readStringField(obj, 'idempotency_key'),
      text: readStringField(obj, 'text'),
      selections: readSelectionsField(obj, 'selections'),
      modelId: readStringField(obj, 'model_id'),
      reasoningLevel: readStringField(obj, 'reasoning_level'),
      skillIds: readStringArrayField(obj, 'skill_ids'),
      budgetMicrocredits: readOptionalInt64Field(obj, 'budget_microcredits') ?? 0,
      queueMode: readStringField(obj, 'queue_mode'),
    };
  });
  if (wire === 'invalid_json') {
    writePublicError(res, 400, 'invalid_json');
    return;
  }
  let out: SendResultDTO;
  try {
    out = await ctx.service.send({
      ownerUserId: auth.userId,
      delegation: auth.delegation,
      delegationClaims: { iat: auth.claims.iat, exp: auth.claims.exp },
      scope: wire.scope,
      sessionId: wire.sessionId,
      idempotencyKey: wire.idempotencyKey,
      text: wire.text,
      selections: wire.selections,
      modelId: wire.modelId,
      reasoningLevel: wire.reasoningLevel,
      skillIds: wire.skillIds,
      budgetMicrocredits: wire.budgetMicrocredits,
      queueMode: wire.queueMode,
    });
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'send_failed');
    return;
  }
  writeJson(res, 200, out);
}

async function handleGetQueue(ctx: HandlerContext, res: ServerResponse, auth: GatewayAuth, sessionId: string): Promise<void> {
  try {
    writeJson(res, 200, await ctx.service.getQueue(auth.userId, sessionId));
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'queue_read_failed');
  }
}

async function handleUpdateQueue(
  ctx: HandlerContext,
  req: IncomingMessage,
  res: ServerResponse,
  auth: GatewayAuth,
  sessionId: string,
): Promise<void> {
  const body = await readRequestBody(req, MAX_SMALL_BODY_BYTES);
  const parsed = parseJsonBody(body, (text) => {
    const obj = parseFirstJsonObject(text);
    return {
      revision: readOptionalInt64Field(obj, 'revision'),
      expectedRevision: readOptionalInt64Field(obj, 'expected_revision'),
      paused: readOptionalBoolField(obj, 'paused'),
      promoteMessageId: readStringField(obj, 'promote_message_id'),
    };
  });
  if (parsed === 'invalid_json') {
    writePublicError(res, 400, 'invalid_json');
    return;
  }
  const revision = decodeRevision(parsed.revision, parsed.expectedRevision);
  if (!revision.ok) {
    writePublicError(res, 400, revision.reason);
    return;
  }
  try {
    await ctx.service.updateQueue(auth.userId, sessionId, {
      expectedRevision: revision.revision,
      paused: parsed.paused,
      promoteMessageId: parsed.promoteMessageId,
    });
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'queue_update_failed');
    return;
  }
  try {
    writeJson(res, 200, await ctx.service.getQueue(auth.userId, sessionId));
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'queue_read_failed');
  }
}

async function handleEditMessage(
  ctx: HandlerContext,
  req: IncomingMessage,
  res: ServerResponse,
  auth: GatewayAuth,
  sessionId: string,
  messageId: string,
): Promise<void> {
  const body = await readRequestBody(req, MAX_LARGE_BODY_BYTES);
  const parsed = parseJsonBody(body, (text) => {
    const obj = parseFirstJsonObject(text);
    return {
      revision: readOptionalInt64Field(obj, 'revision'),
      expectedRevision: readOptionalInt64Field(obj, 'expected_revision'),
      text: readStringField(obj, 'text'),
    };
  });
  if (parsed === 'invalid_json') {
    writePublicError(res, 400, 'invalid_json');
    return;
  }
  const revision = decodeRevision(parsed.revision, parsed.expectedRevision);
  if (!revision.ok) {
    writePublicError(res, 400, revision.reason);
    return;
  }
  let out: QueuedMessageDTO;
  try {
    out = await ctx.service.editMessage(auth.userId, sessionId, messageId, parsed.text, revision.revision);
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'message_edit_failed');
    return;
  }
  writeJson(res, 200, out);
}

async function handleWithdrawMessage(
  ctx: HandlerContext,
  req: IncomingMessage,
  res: ServerResponse,
  auth: GatewayAuth,
  sessionId: string,
  messageId: string,
): Promise<void> {
  if (messageId.trim() === '') {
    // Legacy store looked up the empty id and returned not_found.
    writePublicError(res, 404, 'message_withdraw_failed');
    return;
  }
  const body = await readRequestBody(req, MAX_SMALL_BODY_BYTES);
  const parsed = parseJsonBody(body, (text) => {
    const obj = parseFirstJsonObject(text);
    return {
      revision: readOptionalInt64Field(obj, 'revision'),
      expectedRevision: readOptionalInt64Field(obj, 'expected_revision'),
    };
  });
  if (parsed === 'invalid_json') {
    writePublicError(res, 400, 'invalid_json');
    return;
  }
  const revision = decodeRevision(parsed.revision, parsed.expectedRevision);
  if (!revision.ok) {
    writePublicError(res, 400, revision.reason);
    return;
  }
  try {
    await ctx.service.withdrawMessage(auth.userId, sessionId, messageId, revision.revision);
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'message_withdraw_failed');
    return;
  }
  try {
    writeJson(res, 200, { queue: await ctx.service.getQueue(auth.userId, sessionId) });
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'queue_read_failed');
  }
}

interface ListQuery {
  scopeType?: string;
  scopeId?: string;
  cursor?: string;
  limit?: number;
}

/** Parse the shared page query (`cursor` + positive decimal `limit`). */
function readListQuery(searchParams: URLSearchParams): ListQuery | 'invalid_limit' {
  const rawLimit = searchParams.get('limit');
  let limit: number | undefined;
  if (rawLimit !== null && rawLimit !== '') {
    if (!/^\d+$/.test(rawLimit)) return 'invalid_limit';
    const parsed = Number(rawLimit);
    if (!Number.isSafeInteger(parsed) || parsed <= 0) return 'invalid_limit';
    limit = parsed;
  }
  const scopeType = searchParams.get('scope_type');
  const scopeId = searchParams.get('scope_id');
  const cursor = searchParams.get('cursor');
  const query: ListQuery = {};
  if (scopeType !== null && scopeType !== '') query.scopeType = scopeType;
  if (scopeId !== null && scopeId !== '') query.scopeId = scopeId;
  if (cursor !== null && cursor !== '') query.cursor = cursor;
  if (limit !== undefined) query.limit = limit;
  return query;
}

async function handleListSessions(
  ctx: HandlerContext,
  res: ServerResponse,
  auth: GatewayAuth,
  searchParams: URLSearchParams,
): Promise<void> {
  const query = readListQuery(searchParams);
  if (query === 'invalid_limit') {
    writePublicError(res, 400, 'invalid_limit');
    return;
  }
  try {
    writeJson(res, 200, await ctx.service.listSessions(auth.userId, query));
  } catch (error) {
    if (error instanceof AgentStoreError && error.code === 'invalid') {
      writePublicError(res, 400, 'invalid_cursor');
      return;
    }
    writePublicError(res, httpStatusForError(error), 'session_list_failed');
  }
}

async function handleGetSession(
  ctx: HandlerContext,
  res: ServerResponse,
  auth: GatewayAuth,
  sessionId: string,
): Promise<void> {
  try {
    writeJson(res, 200, await ctx.service.getSession(auth.userId, sessionId));
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'session_not_found');
  }
}

async function handleSessionHistory(
  ctx: HandlerContext,
  res: ServerResponse,
  auth: GatewayAuth,
  sessionId: string,
  searchParams: URLSearchParams,
): Promise<void> {
  const query = readListQuery(searchParams);
  if (query === 'invalid_limit') {
    writePublicError(res, 400, 'invalid_limit');
    return;
  }
  try {
    writeJson(
      res,
      200,
      await ctx.service.sessionHistory(auth.userId, sessionId, {
        ...(query.cursor !== undefined ? { cursor: query.cursor } : {}),
        ...(query.limit !== undefined ? { limit: query.limit } : {}),
      }),
    );
  } catch (error) {
    if (error instanceof AgentStoreError && error.code === 'not_found') {
      writePublicError(res, httpStatusForError(error), 'session_not_found');
      return;
    }
    if (error instanceof AgentStoreError && error.code === 'invalid') {
      writePublicError(res, 400, 'invalid_cursor');
      return;
    }
    writePublicError(res, httpStatusForError(error), 'session_history_failed');
  }
}

async function handleListSessionMessages(
  ctx: HandlerContext,
  res: ServerResponse,
  auth: GatewayAuth,
  sessionId: string,
  searchParams: URLSearchParams,
): Promise<void> {
  const query = readListQuery(searchParams);
  if (query === 'invalid_limit') {
    writePublicError(res, 400, 'invalid_limit');
    return;
  }
  try {
    writeJson(
      res,
      200,
      await ctx.service.sessionMessages(auth.userId, sessionId, {
        ...(query.cursor !== undefined ? { cursor: query.cursor } : {}),
        ...(query.limit !== undefined ? { limit: query.limit } : {}),
      }),
    );
  } catch (error) {
    if (error instanceof AgentStoreError && error.code === 'not_found') {
      writePublicError(res, httpStatusForError(error), 'session_not_found');
      return;
    }
    if (error instanceof AgentStoreError && error.code === 'invalid') {
      writePublicError(res, 400, 'invalid_cursor');
      return;
    }
    writePublicError(res, httpStatusForError(error), 'session_messages_failed');
  }
}

async function handleGetSessionContext(
  ctx: HandlerContext,
  res: ServerResponse,
  auth: GatewayAuth,
  sessionId: string,
): Promise<void> {
  try {
    writeJson(res, 200, await ctx.service.sessionContext(auth.userId, sessionId));
  } catch (error) {
    if (error instanceof AgentStoreError && error.code === 'not_found') {
      writePublicError(res, httpStatusForError(error), 'session_not_found');
      return;
    }
    writePublicError(res, httpStatusForError(error), 'session_context_failed');
  }
}

async function handleGetSessionTrace(
  ctx: HandlerContext,
  res: ServerResponse,
  auth: GatewayAuth,
  sessionId: string,
): Promise<void> {
  try {
    writeJson(res, 200, await ctx.service.sessionTrace(auth.userId, sessionId));
  } catch (error) {
    if (error instanceof AgentStoreError && error.code === 'not_found') {
      writePublicError(res, httpStatusForError(error), 'session_not_found');
      return;
    }
    writePublicError(res, httpStatusForError(error), 'session_trace_failed');
  }
}

async function handleRenameSession(
  ctx: HandlerContext,
  req: IncomingMessage,
  res: ServerResponse,
  auth: GatewayAuth,
  sessionId: string,
): Promise<void> {
  const body = await readRequestBody(req, MAX_SMALL_BODY_BYTES);
  const parsed = parseJsonBody(body, (text) => {
    const obj = parseFirstJsonObject(text);
    return { title: readStringField(obj, 'title') };
  });
  if (parsed === 'invalid_json') {
    writePublicError(res, 400, 'invalid_json');
    return;
  }
  const title = parsed.title.trim();
  if (title === '') {
    writePublicError(res, 400, 'invalid_title');
    return;
  }
  try {
    writeJson(res, 200, await ctx.service.renameSession(auth.userId, sessionId, title));
  } catch (error) {
    if (error instanceof AgentStoreError && error.code === 'not_found') {
      writePublicError(res, 404, 'session_not_found');
      return;
    }
    writePublicError(res, httpStatusForError(error), 'session_rename_failed');
  }
}

async function handleArchiveSession(
  ctx: HandlerContext,
  res: ServerResponse,
  auth: GatewayAuth,
  sessionId: string,
): Promise<void> {
  let out: SessionDTO;
  try {
    out = await ctx.service.archiveSession(auth.userId, sessionId);
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'session_archive_failed');
    return;
  }
  writeJson(res, 200, out);
}

async function handleDeleteSession(
  ctx: HandlerContext,
  res: ServerResponse,
  auth: GatewayAuth,
  sessionId: string,
): Promise<void> {
  try {
    await ctx.service.softDeleteSession(auth.userId, sessionId);
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'session_delete_failed');
    return;
  }
  let cleaned: boolean;
  try {
    cleaned = await ctx.service.cleanupSession(auth.userId, sessionId);
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'session_cleanup_failed');
    return;
  }
  writeJson(res, 200, deleteResultDTO(sessionId, !cleaned));
}

async function handleListSessionRuns(
  ctx: HandlerContext,
  res: ServerResponse,
  auth: GatewayAuth,
  sessionId: string,
): Promise<void> {
  try {
    await ctx.service.getSession(auth.userId, sessionId);
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'session_not_found');
    return;
  }
  try {
    const runs: RunDTO[] = await ctx.service.listSessionRuns(auth.userId, sessionId);
    writeJson(res, 200, { runs });
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'run_list_failed');
  }
}

async function handleGetRun(ctx: HandlerContext, res: ServerResponse, auth: GatewayAuth, runId: string): Promise<void> {
  let run: RunDTO;
  try {
    run = await ctx.service.getRun(auth.userId, runId);
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'run_not_found');
    return;
  }
  let approvals: ApprovalViewDTO[];
  try {
    approvals = await ctx.service.listRunApprovals(auth.userId, run.id);
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'approval_read_failed');
    return;
  }
  writeJson(res, 200, { run, approvals });
}

async function handleCancelRun(
  ctx: HandlerContext,
  req: IncomingMessage,
  res: ServerResponse,
  auth: GatewayAuth,
  runId: string,
): Promise<void> {
  // Legacy handler ignored any decode error here and defaulted the reason.
  const body = await readRequestBody(req, MAX_SMALL_BODY_BYTES);
  let reason = '';
  if (body.ok) {
    const parsed = parseFirstJsonValue(body.text);
    if (parsed.ok && parsed.value !== null && typeof parsed.value === 'object' && !Array.isArray(parsed.value)) {
      const value = (parsed.value as Record<string, unknown>)['reason'];
      if (typeof value === 'string') reason = value;
    }
  }
  if (reason.trim() === '') reason = 'canceled by user';
  let out: CancelResultDTO;
  try {
    out = await ctx.service.cancelRun(auth.userId, runId, reason);
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'cancel_failed');
    return;
  }
  writeJson(res, 200, out);
}

async function handleDecideApproval(
  ctx: HandlerContext,
  req: IncomingMessage,
  res: ServerResponse,
  auth: GatewayAuth,
  approvalId: string,
): Promise<void> {
  const body = await readRequestBody(req, MAX_SMALL_BODY_BYTES);
  const parsed = parseJsonBody(body, (text) => {
    const obj = parseFirstJsonObject(text);
    return {
      decision: readStringField(obj, 'decision'),
      idempotencyKey: readStringField(obj, 'idempotency_key'),
    };
  });
  if (parsed === 'invalid_json') {
    writePublicError(res, 400, 'invalid_json');
    return;
  }
  let idempotencyKey = parsed.idempotencyKey;
  if (idempotencyKey.trim() === '') idempotencyKey = headerValue(req, 'Idempotency-Key').trim();
  if ((parsed.decision !== 'approve' && parsed.decision !== 'deny') || idempotencyKey.trim() === '') {
    writePublicError(res, 400, 'invalid_decision');
    return;
  }
  let out: ApprovalViewDTO;
  try {
    out = await ctx.service.decideApproval({
      ownerUserId: auth.userId,
      approvalId,
      decision: parsed.decision,
      idempotencyKey,
      credential: parsed.decision === 'approve' ? auth.approvalCredential : undefined,
    });
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'approval_decision_failed');
    return;
  }
  writeJson(res, 200, out);
}

async function handleStreamRunEvents(
  ctx: HandlerContext,
  req: IncomingMessage,
  res: ServerResponse,
  auth: GatewayAuth,
  runId: string,
  searchParams: URLSearchParams,
): Promise<void> {
  const after = parseAfterCursor(
    { after: searchParams.get('after'), afterSeq: searchParams.get('after_seq') },
    req.headers['last-event-id'],
  );
  if (!after.ok) {
    writePublicError(res, 400, 'invalid_after');
    return;
  }
  let run;
  try {
    run = await ctx.service.getRunRecord(auth.userId, runId);
  } catch (error) {
    writePublicError(res, httpStatusForError(error), 'run_not_found');
    return;
  }
  const service = ctx.service;
  await streamRunEvents({
    port: {
      getRun: (ownerUserId, id) => service.getRunRecord(ownerUserId, id),
      listRunEventsAfter: (ownerUserId, id, afterSeq, limit) =>
        service.listRunEventsAfter(ownerUserId, id, afterSeq, limit),
    },
    ownerUserId: auth.userId,
    runId: run.id,
    afterSeq: after.afterSeq,
    initialRun: run,
    req,
    res,
    now: ctx.config.now,
    pollIntervalMs: ctx.config.ssePollIntervalMs,
    batchLimit: ctx.config.sseBatchLimit,
  });
}

async function handleSessionEvents(
  ctx: HandlerContext,
  req: IncomingMessage,
  res: ServerResponse,
  auth: GatewayAuth,
  sessionId: string,
): Promise<void> {
  let initialState;
  try {
    initialState = await ctx.service.sessionEventsState(auth.userId, sessionId);
  } catch (error) {
    // Same owner-scoped fail-closed read as GET .../queue: foreign, missing,
    // deleted or purged sessions are all an indistinguishable 404 before any
    // SSE header is committed.
    const notFound = error instanceof AgentStoreError && error.code === 'not_found';
    writePublicError(res, httpStatusForError(error), notFound ? 'session_not_found' : 'session_events_failed');
    return;
  }
  const service = ctx.service;
  await streamSessionEvents({
    port: { readState: (ownerUserId, id) => service.sessionEventsState(ownerUserId, id) },
    ownerUserId: auth.userId,
    sessionId,
    initialState,
    req,
    res,
    now: ctx.config.now,
    ...(ctx.sessionEvents ? { events: ctx.sessionEvents } : {}),
    heartbeatMs: ctx.config.sessionEventsHeartbeatMs,
    fallbackPollMs: ctx.config.sessionEventsFallbackPollMs,
  });
}

async function handleInternalApproval(
  ctx: HandlerContext,
  res: ServerResponse,
  auth: GatewayAuth,
  method: string,
  path: string,
): Promise<void> {
  const prefix = '/internal/agent/approvals/';
  if (!path.startsWith(prefix)) {
    writePlatformError(res, 404, 'not_found', 'not found');
    return;
  }
  if (method !== 'GET') {
    writePublicError(res, 405, 'method_not_allowed');
    return;
  }
  const approvalId = path.slice(prefix.length);
  if (approvalId === '' || approvalId === '.' || approvalId === '..' || approvalId.includes('/') || approvalId.includes('\\')) {
    writePlatformError(res, 404, 'not_found', 'approval not found');
    return;
  }
  let binding: ApprovalBindingDTO;
  try {
    binding = await ctx.service.getApprovalBinding(auth.userId, approvalId);
  } catch (error) {
    if (error instanceof AgentStoreError && error.code === 'not_found') {
      writePlatformError(res, 404, 'not_found', 'approval not found');
      return;
    }
    writePlatformError(res, 500, 'internal', 'internal error', true);
    return;
  }
  writeJson(res, 200, binding);
}

async function route(
  ctx: HandlerContext,
  req: IncomingMessage,
  res: ServerResponse,
): Promise<void> {
  const method = (req.method ?? '').toUpperCase();
  let url: URL;
  try {
    url = new URL(req.url ?? '/', 'http://agent.internal');
  } catch {
    writePublicError(res, 404, 'not_found');
    return;
  }
  let path: string | null;
  try {
    path = decodeURIComponent(url.pathname);
  } catch {
    path = null;
  }
  const internalHint =
    url.pathname.startsWith('/internal/') || (path !== null && path.startsWith('/internal/'));

  let auth: GatewayAuth;
  try {
    auth = authenticateGatewayRequest(req.headers, {
      delegationKey: ctx.config.delegationKey,
      now: ctx.config.now,
      clockSkewMs: ctx.config.clockSkewMs,
    });
  } catch (error) {
    if (error instanceof AgentAuthError) {
      writeAuthError(res, error, internalHint);
      return;
    }
    throw error;
  }

  if (path === null) {
    if (internalHint) writePlatformError(res, 404, 'not_found', 'not found');
    else writePublicError(res, 404, 'not_found');
    return;
  }
  if (path.startsWith('/internal/')) {
    await handleInternalApproval(ctx, res, auth, method, path);
    return;
  }

  const matched = matchPublicRoute(method, path);
  switch (matched.kind) {
    case 'send':
      await handleSend(ctx, req, res, auth);
      return;
    case 'decide':
      await handleDecideApproval(ctx, req, res, auth, matched.approvalId);
      return;
    case 'cancel':
      await handleCancelRun(ctx, req, res, auth, matched.runId);
      return;
    case 'events':
      await handleStreamRunEvents(ctx, req, res, auth, matched.runId, url.searchParams);
      return;
    case 'getRun':
      await handleGetRun(ctx, res, auth, matched.runId);
      return;
    case 'listSessionRuns':
      await handleListSessionRuns(ctx, res, auth, matched.sessionId);
      return;
    case 'listSessions':
      await handleListSessions(ctx, res, auth, url.searchParams);
      return;
    case 'getSession':
      await handleGetSession(ctx, res, auth, matched.sessionId);
      return;
    case 'sessionHistory':
      await handleSessionHistory(ctx, res, auth, matched.sessionId, url.searchParams);
      return;
    case 'listSessionMessages':
      await handleListSessionMessages(ctx, res, auth, matched.sessionId, url.searchParams);
      return;
    case 'getSessionContext':
      await handleGetSessionContext(ctx, res, auth, matched.sessionId);
      return;
    case 'getSessionTrace':
      await handleGetSessionTrace(ctx, res, auth, matched.sessionId);
      return;
    case 'renameSession':
      await handleRenameSession(ctx, req, res, auth, matched.sessionId);
      return;
    case 'getQueue':
      await handleGetQueue(ctx, res, auth, matched.sessionId);
      return;
    case 'sessionEvents':
      await handleSessionEvents(ctx, req, res, auth, matched.sessionId);
      return;
    case 'updateQueue':
      await handleUpdateQueue(ctx, req, res, auth, matched.sessionId);
      return;
    case 'editMessage':
      await handleEditMessage(ctx, req, res, auth, matched.sessionId, matched.messageId);
      return;
    case 'withdrawMessage':
      await handleWithdrawMessage(ctx, req, res, auth, matched.sessionId, matched.messageId);
      return;
    case 'archiveSession':
      await handleArchiveSession(ctx, res, auth, matched.sessionId);
      return;
    case 'deleteSession':
      await handleDeleteSession(ctx, res, auth, matched.sessionId);
      return;
    case 'methodNotAllowed':
      writePublicError(res, 405, 'method_not_allowed');
      return;
    default:
      writePublicError(res, 404, 'not_found');
  }
}

function validateStore(store: ManagementHandlerOptions['store']): void {
  if (!store || typeof store !== 'object') throw new Error('management: store is required');
  const s = store as unknown as Record<string, unknown>;
  for (const name of ['sessions', 'runs', 'leases', 'approvals', 'delegations', 'cleanup']) {
    if (!s[name] || typeof s[name] !== 'object') {
      throw new Error(`management: store.${name} is required`);
    }
  }
}

/**
 * Create the management request handler. Validates configuration up front and
 * binds only the store facades and the delegation verification key/clock; no
 * mutable cross-request state is held.
 */
export function createManagementHandler(options: ManagementHandlerOptions): ManagementHandler {
  if (!options || typeof options !== 'object') throw new Error('management: options are required');
  validateStore(options.store);
  const config = resolveManagementConfig(options.config);
  const service = createManagementService({
    store: options.store,
    config,
    ...(options.platform ? { platform: options.platform } : {}),
    ...(options.sessionEvents ? { sessionEvents: options.sessionEvents } : {}),
  });
  const ctx: HandlerContext = {
    service,
    config,
    ...(options.sessionEvents ? { sessionEvents: options.sessionEvents } : {}),
  };
  const handle = async (req: IncomingMessage, res: ServerResponse): Promise<void> => {
    // Early auth/decode errors answer before the request body is consumed.
    // Drain any remaining body once the response is finished so a keep-alive
    // connection is not poisoned by unread bytes (which would surface as a
    // socket hang up on the next request).
    res.once('finish', () => {
      if (!req.readableEnded) req.resume();
    });
    try {
      await route(ctx, req, res);
    } catch {
      // Never echo errors (they may carry SQL / credential context) or tokens.
      if (!res.headersSent) {
        writePublicError(res, 500, 'internal');
      } else if (!res.writableEnded && !res.destroyed) {
        try {
          res.end();
        } catch {
          // Socket already closed.
        }
      }
    }
  };
  return {
    handle,
    createServer(): Server {
      return createServer((req, res) => {
        void handle(req, res);
      });
    },
  };
}

/** Convenience: `createManagementHandler(options).createServer()`. */
export function createManagementServer(options: ManagementHandlerOptions): Server {
  return createManagementHandler(options).createServer();
}

export type { ManagementConfig, ResolvedManagementConfig };
