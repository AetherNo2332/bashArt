import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AgentApprovalViewDTO,
  AgentCancelResultDTO,
  AgentDeleteResultDTO,
  AgentError,
  AgentEventDTO,
  AgentListSessionsQuery,
  AgentPublicModelDTO,
  AgentQueueDTO,
  AgentQueuedMessageDTO,
  AgentRunDTO,
  AgentRunPageDTO,
  AgentSendResultDTO,
  AgentSessionContextDTO,
  AgentSessionDTO,
  AgentSessionHistoryQuery,
  AgentSessionMessagePageDTO,
  AgentSessionMessagesQuery,
  AgentSessionPageDTO,
  AgentSessionTraceDTO,
} from './contracts'
import type { AgentManagementPort, AgentPublicModelsPort } from './ports'

export interface AgentAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export interface AgentAdapter extends AgentManagementPort, AgentPublicModelsPort {}

function joinUrl(baseUrl: string, path: string): string {
  return `${baseUrl.replace(/\/$/, '')}${path}`
}

function withQuery(path: string, query: object): string {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(query)) {
    if (value === undefined || value === null || value === '') continue
    params.set(key, String(value))
  }
  const encoded = params.toString()
  return encoded === '' ? path : `${path}?${encoded}`
}

function classify(code: string, status: number, message: string): AgentError {
  let kind: AgentError['kind'] = 'unknown'
  if (status === 401 || code === 'unauthenticated') kind = 'unauthenticated'
  else if (status === 403 || code === 'owner_inactive') kind = 'forbidden'
  else if (status === 404 || code === 'not_found') kind = 'not_found'
  else if (status === 409) kind = 'conflict'
  else if (status === 503 || code === 'agent_unavailable') kind = 'unavailable'
  else if (status === 400) kind = 'invalid'
  return { kind, status, code, message }
}

function normalize(err: unknown): AgentError {
  if (err instanceof HttpError) return classify(err.code ?? '', err.status, err.message)
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  return {
    kind: 'network',
    status: 0,
    code: '',
    message: err instanceof Error ? err.message : String(err),
  }
}

function parseSseData(raw: string): AgentEventDTO | null {
  const dataLines: string[] = []
  for (const line of raw.split(/\r?\n/)) {
    if (line.startsWith('data:')) dataLines.push(line.slice(5).trimStart())
  }
  if (dataLines.length === 0) return null
  const payload = dataLines.join('\n')
  if (!payload || payload === '[DONE]') return null
  return JSON.parse(payload) as AgentEventDTO
}

export function createAgentAdapter(deps: AgentAdapterDeps): AgentAdapter {
  const baseUrl = deps.baseUrl ?? ''
  const fetchImpl = deps.fetchImpl

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  const send = <T>(
    method: 'GET' | 'POST' | 'PATCH' | 'DELETE',
    path: string,
    body?: unknown,
    signal?: AbortSignal,
    extraHeaders?: Record<string, string>,
  ): Promise<T> =>
    run(() =>
      requestJson<T>(
        joinUrl(baseUrl, path),
        {
          method,
          credentials: 'include',
          headers: {
            ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
            ...extraHeaders,
          },
          ...(body === undefined ? {} : { body: JSON.stringify(body) }),
          signal,
        },
        fetchImpl,
      ),
    )

  return {
    listSessions: (query: AgentListSessionsQuery = {}, signal) =>
      send<AgentSessionPageDTO>('GET', withQuery('/agent/sessions', query), undefined, signal),
    getSession: (sessionId, signal) =>
      send<AgentSessionDTO>(
        'GET',
        `/agent/sessions/${encodeURIComponent(sessionId)}`,
        undefined,
        signal,
      ),
    sessionHistory: (sessionId, query: AgentSessionHistoryQuery = {}, signal) =>
      send<AgentRunPageDTO>(
        'GET',
        withQuery(`/agent/sessions/${encodeURIComponent(sessionId)}/history`, query),
        undefined,
        signal,
      ),
    sessionMessages: (sessionId, query: AgentSessionMessagesQuery = {}, signal) =>
      send<AgentSessionMessagePageDTO>(
        'GET',
        withQuery(`/agent/sessions/${encodeURIComponent(sessionId)}/messages`, query),
        undefined,
        signal,
      ),
    getSessionContext: (sessionId, signal) =>
      send<AgentSessionContextDTO>(
        'GET',
        `/agent/sessions/${encodeURIComponent(sessionId)}/context`,
        undefined,
        signal,
      ),
    getSessionTrace: (sessionId, signal) =>
      send<AgentSessionTraceDTO>(
        'GET',
        `/agent/sessions/${encodeURIComponent(sessionId)}/trace`,
        undefined,
        signal,
      ),
    renameSession: (sessionId, title, signal) =>
      send<AgentSessionDTO>(
        'PATCH',
        `/agent/sessions/${encodeURIComponent(sessionId)}`,
        { title },
        signal,
      ),
    sendMessage: (req, signal) =>
      send<AgentSendResultDTO>(
        'POST',
        '/agent/conversations/messages',
        req,
        signal,
        // 公开发送以上送正文 `idempotency_key` 为准；同时透传标准头，网关会原样转发。
        req.idempotency_key ? { 'Idempotency-Key': req.idempotency_key } : undefined,
      ),
    async listModels(signal) {
      // baseUrl 默认 `/api`，因此 `/models` 即公开目录 `GET /api/models`；不走 admin 面。
      const models = await send<AgentPublicModelDTO[]>(
        'GET',
        '/models',
        undefined,
        signal,
        { Accept: 'application/json' },
      )
      return Array.isArray(models) ? models : []
    },
    getQueue: (sessionId, signal) =>
      send<AgentQueueDTO>(
        'GET',
        `/agent/sessions/${encodeURIComponent(sessionId)}/queue`,
        undefined,
        signal,
      ),
    updateQueue: (sessionId, req, signal) =>
      send<AgentQueueDTO>(
        'PATCH',
        `/agent/sessions/${encodeURIComponent(sessionId)}/queue`,
        req,
        signal,
      ),
    editQueuedMessage: (sessionId, messageId, req, signal) =>
      send<AgentQueuedMessageDTO>(
        'PATCH',
        `/agent/sessions/${encodeURIComponent(sessionId)}/messages/${encodeURIComponent(messageId)}`,
        req,
        signal,
      ),
    async deleteQueuedMessage(sessionId, messageId, expectedRevision, signal) {
      const res = await send<{ queue: AgentQueueDTO }>(
        'DELETE',
        `/agent/sessions/${encodeURIComponent(sessionId)}/messages/${encodeURIComponent(messageId)}`,
        { expected_revision: expectedRevision },
        signal,
      )
      return res.queue
    },
    async withdrawQueuedMessage(sessionId, messageId, expectedRevision, signal) {
      const res = await send<{ queue: AgentQueueDTO }>(
        'POST',
        `/agent/sessions/${encodeURIComponent(sessionId)}/messages/${encodeURIComponent(messageId)}/withdraw`,
        { expected_revision: expectedRevision },
        signal,
      )
      return res.queue
    },
    archiveSession: (sessionId, signal) =>
      send<AgentSessionDTO>(
        'POST',
        `/agent/sessions/${encodeURIComponent(sessionId)}/archive`,
        {},
        signal,
      ),
    deleteSession: (sessionId, signal) =>
      send<AgentDeleteResultDTO>(
        'DELETE',
        `/agent/sessions/${encodeURIComponent(sessionId)}`,
        undefined,
        signal,
      ),
    async listRuns(sessionId, signal) {
      const res = await send<{ runs: AgentRunDTO[] }>(
        'GET',
        `/agent/sessions/${encodeURIComponent(sessionId)}/runs`,
        undefined,
        signal,
      )
      return res.runs ?? []
    },
    getRun: (runId, signal) =>
      send<{ run: AgentRunDTO; approvals: AgentApprovalViewDTO[] }>(
        'GET',
        `/agent/runs/${encodeURIComponent(runId)}`,
        undefined,
        signal,
      ),
    cancelRun: (runId, reason, signal) =>
      send<AgentCancelResultDTO>(
        'POST',
        `/agent/runs/${encodeURIComponent(runId)}/cancel`,
        reason ? { reason } : {},
        signal,
      ),
    decideApproval: (approvalId, decision, idempotencyKey, signal) =>
      send<AgentApprovalViewDTO>(
        'POST',
        `/agent/approvals/${encodeURIComponent(approvalId)}/decide`,
        { decision, ...(idempotencyKey ? { idempotency_key: idempotencyKey } : {}) },
        signal,
        idempotencyKey ? { 'Idempotency-Key': idempotencyKey } : undefined,
      ),
    async *streamRunEvents(runId, afterSeq, signal) {
      if (signal.aborted) return
      const query = afterSeq !== null ? `?after=${encodeURIComponent(String(afterSeq))}` : ''
      let response: Response
      try {
        response = await fetchImpl(
          joinUrl(baseUrl, `/agent/runs/${encodeURIComponent(runId)}/events${query}`),
          {
            method: 'GET',
            credentials: 'include',
            headers: { Accept: 'text/event-stream' },
            signal,
          },
        )
      } catch (err) {
        if (signal.aborted || (err instanceof Error && err.name === 'AbortError')) return
        throw normalize(err)
      }
      if (!response.ok) {
        let code = ''
        let message = `HTTP ${response.status}`
        try {
          const text = await response.text()
          const parsed = JSON.parse(text) as { error?: unknown }
          if (typeof parsed.error === 'string') {
            code = parsed.error
            message = parsed.error
          } else if (
            parsed.error !== null &&
            typeof parsed.error === 'object' &&
            typeof (parsed.error as { code?: unknown }).code === 'string'
          ) {
            code = (parsed.error as { code: string }).code
            const inner = (parsed.error as { message?: unknown }).message
            if (typeof inner === 'string' && inner !== '') message = inner
          }
        } catch {
          // keep fallback
        }
        throw classify(code, response.status, message)
      }
      if (!response.body) {
        throw { kind: 'network', status: 0, code: '', message: 'SSE response has no body' } satisfies AgentError
      }
      const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
      let buffer = ''
      try {
        while (!signal.aborted) {
          const { done, value } = await reader.read()
          if (done) break
          buffer += value
          // Normalise CRLF only after both bytes are present so a chunk split
          // between "\r" and "\n" is not mistaken for an extra event boundary.
          buffer = buffer.replace(/\r\n/g, '\n')
          let boundary = buffer.indexOf('\n\n')
          while (boundary >= 0) {
            const raw = buffer.slice(0, boundary)
            buffer = buffer.slice(boundary + 2)
            const event = parseSseData(raw)
            if (event) yield event
            boundary = buffer.indexOf('\n\n')
          }
        }
        // A stream may close without a trailing blank line; still deliver the
        // last complete data frame when the caller has not aborted.
        if (!signal.aborted && buffer.trim() !== '') {
          const event = parseSseData(buffer)
          if (event) yield event
        }
      } catch (err) {
        // Cancelling a fetch body surfaces AbortError; end the iterator rather
        // than leaking a DOMException past the capability port.
        if (signal.aborted || (err instanceof Error && err.name === 'AbortError')) return
        throw normalize(err)
      } finally {
        try {
          await reader.cancel()
        } catch {
          // The stream may already be closed; releaseLock below is the only requirement.
        }
        reader.releaseLock()
      }
    },
  }
}
