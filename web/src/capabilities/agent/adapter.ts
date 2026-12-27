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
  AgentSessionEventDTO,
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
  /**
   * Session SSE 重连退避的 sleep 接缝（仅测试注入；缺省为可被 AbortSignal 立即
   * 唤醒并清除 timer 的 setTimeout）。默认退避序列：500 → 1000 → 2000 → 4000 →
   * 8000 → 10000 → 10000…ms（封顶 10s），收到 snapshot 归零。
   */
  sleep?: (ms: number, signal: AbortSignal) => Promise<void>
}

export interface AgentAdapter extends AgentManagementPort, AgentPublicModelsPort {
  subscribeSessionEvents(
    sessionId: string,
    lastEventId: string | null,
    signal: AbortSignal,
  ): AsyncIterable<AgentSessionEventDTO>
}

const SESSION_EVENT_INITIAL_BACKOFF_MS = 500
const SESSION_EVENT_MAX_BACKOFF_MS = 10_000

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

function isAbortLike(error: unknown): boolean {
  if (typeof error !== 'object' || error === null) return false
  const record = error as { kind?: unknown; name?: unknown }
  return record.kind === 'aborted' || record.name === 'AbortError'
}

function makeAbortError(): Error {
  const error = new Error('The operation was aborted.')
  error.name = 'AbortError'
  return error
}

/** 等 fetch 时同时监听 abort：即使 fetch 实现不响应 signal，也能立即结束等待。 */
function waitWithAbort<T>(promise: Promise<T>, signal: AbortSignal): Promise<T> {
  if (signal.aborted) return Promise.reject(makeAbortError())
  return new Promise<T>((resolve, reject) => {
    const onAbort = () => reject(makeAbortError())
    signal.addEventListener('abort', onAbort, { once: true })
    promise.then(
      (value) => {
        signal.removeEventListener('abort', onAbort)
        resolve(value)
      },
      (error: unknown) => {
        signal.removeEventListener('abort', onAbort)
        reject(error)
      },
    )
  })
}

/** 默认退避等待：abort 立即 resolve 并移除 timer / listener。 */
function defaultSleep(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise<void>((resolve) => {
    if (signal.aborted) {
      resolve()
      return
    }
    let settled = false
    const finish = () => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      signal.removeEventListener('abort', finish)
      resolve()
    }
    const timer = setTimeout(finish, ms)
    signal.addEventListener('abort', finish, { once: true })
  })
}

function isFatalSessionError(error: unknown): boolean {
  if (typeof error !== 'object' || error === null) return false
  const kind = (error as { kind?: unknown }).kind
  return kind === 'not_found' || kind === 'forbidden'
}

interface SseFrame {
  id?: string
  event?: string
  data: string
}

/**
 * 解析一帧 SSE：忽略 `: ping` 注释行与空行，支持多行 `data:` 与可选 `id:` /
 * `event:` 字段。注释-only 帧返回 null。
 */
function parseSseFrame(raw: string): SseFrame | null {
  let id: string | undefined
  let event: string | undefined
  const dataLines: string[] = []
  for (const line of raw.split('\n')) {
    if (line === '' || line.startsWith(':')) continue
    const colon = line.indexOf(':')
    const field = colon === -1 ? line : line.slice(0, colon)
    let value = colon === -1 ? '' : line.slice(colon + 1)
    if (value.startsWith(' ')) value = value.slice(1)
    if (field === 'id') {
      if (value !== '') id = value
    } else if (field === 'event') {
      event = value
    } else if (field === 'data') {
      dataLines.push(value)
    }
  }
  if (dataLines.length === 0) return null
  return {
    ...(id !== undefined ? { id } : {}),
    ...(event !== undefined ? { event } : {}),
    data: dataLines.join('\n'),
  }
}

function parseSessionEventPayload(raw: string, expectedSessionId: string): AgentSessionEventDTO | null {
  const payload = raw.trim()
  if (payload === '' || payload === '[DONE]') return null
  let parsed: unknown
  try {
    parsed = JSON.parse(payload)
  } catch {
    return null
  }
  if (typeof parsed !== 'object' || parsed === null) return null
  const record = parsed as Partial<AgentSessionEventDTO>
  if (record.kind !== 'snapshot' && record.kind !== 'state') return null
  if (typeof record.session_id !== 'string' || record.session_id !== expectedSessionId) return null
  if (typeof record.revision !== 'number' || !Number.isFinite(record.revision)) return null
  if (typeof record.at !== 'string') return null
  if (typeof record.queue !== 'object' || record.queue === null) return null
  if (record.active_run !== null && (typeof record.active_run !== 'object' || record.active_run === undefined)) {
    return null
  }
  return parsed as AgentSessionEventDTO
}

export function createAgentAdapter(deps: AgentAdapterDeps): AgentAdapter {
  const baseUrl = deps.baseUrl ?? ''
  const fetchImpl = deps.fetchImpl
  const sleep = deps.sleep ?? defaultSleep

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
    async *subscribeSessionEvents(sessionId, lastEventId, signal) {
      if (signal.aborted) return
      const url = joinUrl(baseUrl, `/agent/sessions/${encodeURIComponent(sessionId)}/events`)
      let cursor = lastEventId?.trim() ?? ''
      let backoff = SESSION_EVENT_INITIAL_BACKOFF_MS
      while (!signal.aborted) {
        try {
          const headers: Record<string, string> = { Accept: 'text/event-stream' }
          if (cursor !== '') headers['Last-Event-ID'] = cursor
          const response = await waitWithAbort(
            Promise.resolve().then(() =>
              fetchImpl(url, {
                method: 'GET',
                credentials: 'include',
                headers,
                signal,
              }),
            ),
            signal,
          )
          if (signal.aborted) return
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
            if (signal.aborted) return
            const failure = classify(code, response.status, message)
            // 404 / 403 不再重试：会话不存在或无权访问，重连不会改变结果。
            if (failure.kind === 'not_found' || failure.kind === 'forbidden') throw failure
          } else if (!response.body) {
            // 没有 body 视同一次可重试的流中断。
          } else {
            const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
            const onAbort = () => {
              // abort 时主动取消底层流，让 pending read 立即结束；finally 负责 releaseLock。
              void reader.cancel().catch(() => {})
            }
            signal.addEventListener('abort', onAbort, { once: true })
            let buffer = ''
            try {
              const dispatch = (frame: SseFrame): AgentSessionEventDTO | null => {
                if (frame.data === '') return null
                const event = parseSessionEventPayload(frame.data, sessionId)
                if (!event) return null
                // 只有真正解析并交给调用方的帧才推进 Last-Event-ID，避免坏帧把重连游标推进到未消费位置。
                if (frame.id !== undefined) cursor = frame.id
                if (event.kind === 'snapshot') backoff = SESSION_EVENT_INITIAL_BACKOFF_MS
                return event
              }
              while (!signal.aborted) {
                const { done, value } = await reader.read()
                if (done) break
                buffer += value
                // Normalise CRLF only after both bytes are present so a chunk split
                // between "\r" and "\n" is not mistaken for an extra event boundary.
                buffer = buffer.replace(/\r\n/g, '\n')
                let boundary = buffer.indexOf('\n\n')
                while (boundary >= 0) {
                  const rawFrame = buffer.slice(0, boundary)
                  buffer = buffer.slice(boundary + 2)
                  boundary = buffer.indexOf('\n\n')
                  const frame = parseSseFrame(rawFrame)
                  if (!frame) continue
                  const event = dispatch(frame)
                  if (!event) continue
                  yield event
                  if (signal.aborted) break
                }
              }
              // Tolerate a last complete frame that closed without a trailing blank line.
              if (!signal.aborted && buffer.trim() !== '') {
                const frame = parseSseFrame(buffer)
                const event = frame ? dispatch(frame) : null
                if (event) yield event
              }
            } finally {
              signal.removeEventListener('abort', onAbort)
              try {
                await reader.cancel()
              } catch {
                // The stream may already be closed; releaseLock below is the only requirement.
              }
              reader.releaseLock()
            }
          }
        } catch (error) {
          if (signal.aborted || isAbortLike(error)) return
          if (isFatalSessionError(error)) throw error
          const normalized = normalize(error)
          if (normalized.kind === 'aborted') return
          if (isFatalSessionError(normalized)) throw normalized
          // 其余失败（网络 / 5xx / 流中断）走有界退避重连。
        }
        if (signal.aborted) return
        await sleep(backoff, signal)
        if (signal.aborted) return
        backoff = Math.min(backoff * 2, SESSION_EVENT_MAX_BACKOFF_MS)
      }
    },
  }
}
