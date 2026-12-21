import { z } from 'zod'
import { HttpError, requestJson, type FetchLike } from './http'

/**
 * canvas wire 合同（唯一 wire 知识落点）。
 *
 * 这里只认**传输形状**：字段名、URL、信封、SSE 帧、游标编码、reason 字符串。
 * `features/canvas` 的 model 不 import 本文件；规范化映射在
 * `features/canvas/api/http-transport.ts`。外协后端若改名/改路径，只改本文件。
 */

const fieldValueSchema = z.union([
  z.string(),
  z.number(),
  z.boolean(),
  z.null(),
  z.record(z.string(), z.unknown()),
  z.array(z.unknown()),
])

const fieldRecordSchema = z.record(z.string(), fieldValueSchema)

export const wireNodeSchema = z
  .object({
    id: z.string(),
    type: z.string(),
    version: z.number().optional(),
    fields: fieldRecordSchema.optional(),
    settings: fieldRecordSchema.optional(),
    runtime: z.record(z.string(), z.unknown()).optional(),
  })
  .passthrough()

export const wireViewSchema = z
  .object({
    canvasId: z.string(),
    revision: z.number(),
    nodes: z.array(wireNodeSchema),
  })
  .passthrough()

export const wireFieldWriteSchema = z
  .object({
    nodeId: z.string(),
    path: z.string(),
    op: z.enum(['set', 'unset']).optional(),
    value: fieldValueSchema.optional(),
    baseVersion: z.number().optional(),
  })
  .passthrough()

export const wireCommandSchema = z
  .object({
    surface: z.enum(['user', 'program', 'agent']),
    opId: z.string(),
    baseRevision: z.number(),
    creates: z
      .array(
        z
          .object({
            type: z.string(),
            fields: fieldRecordSchema.optional(),
          })
          .passthrough(),
      )
      .optional(),
    deletes: z.array(z.string()).optional(),
    fieldWrites: z.array(wireFieldWriteSchema).optional(),
  })
  .passthrough()

const wireConflictSchema = z
  .object({
    type: z.string(),
    nodeId: z.string().optional(),
    path: z.string().optional(),
    serverVersion: z.number().optional(),
    clientBaseVersion: z.number().optional(),
  })
  .passthrough()

/** 与后端 api.SettingNote 一致：切模型归一标注（reason / field / from? / to?）。 */
export const wireSettingNoteSchema = z
  .object({
    reason: z.string(),
    field: z.string(),
    from: z.string().optional(),
    to: z.string().optional(),
  })
  .passthrough()

/** 与后端 api.ChangeOp 一致：扁平 fields + unset + notes，不再携带 version/scopeId/settings/runtime/notice。 */
export const wireChangeOpSchema = z
  .object({
    seq: z.number().optional(),
    type: z.string(),
    nodeId: z.string().optional(),
    nodeType: z.string().optional(),
    fields: fieldRecordSchema.optional(),
    unset: z.array(z.string()).optional(),
    notes: z.array(wireSettingNoteSchema).optional(),
  })
  .passthrough()

export const wireReceiptSchema = z
  .object({
    revision: z.number(),
    changes: z.array(wireChangeOpSchema).optional(),
    conflicts: z.array(wireConflictSchema).optional(),
  })
  .passthrough()

export const wireChangeFrameSchema = z
  .object({
    cursor: z.string(),
    revision: z.number().optional(),
    seq: z.number().optional(),
    final: z.boolean().optional(),
    surface: z.enum(['user', 'program', 'agent']).optional(),
    ops: z.array(wireChangeOpSchema).optional(),
  })
  .passthrough()

export const wireHeadSchema = z.object({ revision: z.number() }).passthrough()

export const wireCanvasSummarySchema = z
  .object({
    id: z.string(),
    title: z.string(),
    nodeCount: z.number(),
    createdAt: z.string(),
    updatedAt: z.string(),
    projectId: z.string().nullable().optional(),
  })
  .passthrough()

export const wireCanvasListSchema = z.object({ items: z.array(wireCanvasSummarySchema) }).passthrough()

export const wireCanvasCreatedSchema = z
  .object({ canvasId: z.string(), revision: z.number() })
  .passthrough()

export type WireView = z.infer<typeof wireViewSchema>
export type WireNode = z.infer<typeof wireNodeSchema>
export type WireChangeOp = z.infer<typeof wireChangeOpSchema>
export type WireSettingNote = z.infer<typeof wireSettingNoteSchema>
export type WireReceipt = z.infer<typeof wireReceiptSchema>
export type WireChangeFrame = z.infer<typeof wireChangeFrameSchema>
export type WireFieldWrite = z.infer<typeof wireFieldWriteSchema>
export type WireCommand = z.infer<typeof wireCommandSchema>
export type WireCanvasSummary = z.infer<typeof wireCanvasSummarySchema>
export type WireCanvasList = z.infer<typeof wireCanvasListSchema>
export type WireCanvasCreated = z.infer<typeof wireCanvasCreatedSchema>

export class WireProtocolError extends Error {
  constructor(message: string) {
    super(message)
    this.name = 'WireProtocolError'
  }
}

/** 默认端点形状：外协不同则只改这里（以及对应的 map 函数）。 */
export interface CanvasHttpClientOptions {
  baseUrl: string
  fetchImpl?: FetchLike
  /** 额外请求头（鉴权等），由装配层提供，读请求时才求值。 */
  headers?: () => Record<string, string>
}

export interface CanvasHttpClient {
  read(canvasId: string, signal?: AbortSignal): Promise<WireView>
  apply(canvasId: string, command: WireCommand, signal?: AbortSignal): Promise<WireReceipt>
  head(canvasId: string, signal?: AbortSignal): Promise<{ revision: number }>
  changes(canvasId: string, cursor: string | null, signal: AbortSignal): AsyncIterable<WireChangeFrame>
  list(signal?: AbortSignal): Promise<WireCanvasList>
  create(title: string, signal?: AbortSignal): Promise<WireCanvasCreated>
  rename(canvasId: string, title: string, signal?: AbortSignal): Promise<WireCanvasSummary>
  remove(canvasId: string, signal?: AbortSignal): Promise<void>
}

function sseFrameToJson(raw: string): unknown | null {
  const dataLines: string[] = []
  for (const line of raw.split(/\r?\n/)) {
    if (line.startsWith('data:')) dataLines.push(line.slice(5).trimStart())
  }
  if (dataLines.length === 0) return null
  const payload = dataLines.join('\n')
  if (payload === '' || payload === '[DONE]') return null
  try {
    return JSON.parse(payload)
  } catch {
    throw new WireProtocolError('SSE data 不是合法 JSON')
  }
}

export function createCanvasHttpClient(options: CanvasHttpClientOptions): CanvasHttpClient {
  const fetchImpl: FetchLike = options.fetchImpl ?? fetch
  const base = options.baseUrl.replace(/\/$/, '')
  const headers = (accept: string): Record<string, string> => ({
    accept,
    ...options.headers?.(),
  })
  const canvasUrl = (canvasId: string, suffix = ''): string =>
    `${base}/canvases/${encodeURIComponent(canvasId)}${suffix}`

  return {
    async read(canvasId, signal) {
      const body = await requestJson<unknown>(
        canvasUrl(canvasId),
        { method: 'GET', headers: headers('application/json'), ...(signal ? { signal } : {}) },
        fetchImpl,
      )
      const parsed = wireViewSchema.safeParse(body)
      if (!parsed.success) throw new WireProtocolError(`view 形状不符: ${parsed.error.message}`)
      return parsed.data
    },

    async apply(canvasId, command, signal) {
      const body = await requestJson<unknown>(
        canvasUrl(canvasId, '/commands'),
        {
          method: 'POST',
          headers: { ...headers('application/json'), 'content-type': 'application/json' },
          body: JSON.stringify(command),
          ...(signal ? { signal } : {}),
        },
        fetchImpl,
      )
      const parsed = wireReceiptSchema.safeParse(body)
      if (!parsed.success) throw new WireProtocolError(`receipt 形状不符: ${parsed.error.message}`)
      return parsed.data
    },

    async head(canvasId, signal) {
      const body = await requestJson<unknown>(
        canvasUrl(canvasId, '/head'),
        { method: 'GET', headers: headers('application/json'), ...(signal ? { signal } : {}) },
        fetchImpl,
      )
      const parsed = wireHeadSchema.safeParse(body)
      if (!parsed.success) throw new WireProtocolError(`head 形状不符: ${parsed.error.message}`)
      return parsed.data
    },

    async *changes(canvasId, cursor, signal) {
      const query = cursor === null ? '' : `?after=${encodeURIComponent(cursor)}`
      const response = await fetchImpl(canvasUrl(canvasId, `/changes${query}`), {
        method: 'GET',
        headers: headers('text/event-stream'),
        signal,
      })
      if (!response.ok) {
        throw new HttpError(response.status, `SSE HTTP ${response.status}`)
      }
      if (!response.body) throw new WireProtocolError('SSE 响应无 body')
      const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
      let buffer = ''
      try {
        while (!signal.aborted) {
          const { done, value } = await reader.read()
          if (done) break
          buffer += value
          let boundary = buffer.indexOf('\n\n')
          while (boundary >= 0) {
            const raw = buffer.slice(0, boundary)
            buffer = buffer.slice(boundary + 2)
            const json = sseFrameToJson(raw)
            if (json !== null) {
              const parsed = wireChangeFrameSchema.safeParse(json)
              if (!parsed.success) {
                throw new WireProtocolError(`change 帧形状不符: ${parsed.error.message}`)
              }
              yield parsed.data
            }
            boundary = buffer.indexOf('\n\n')
          }
        }
      } finally {
        reader.releaseLock()
      }
    },

    async list(signal) {
      const body = await requestJson<unknown>(
        `${base}/canvases`,
        { method: 'GET', headers: headers('application/json'), ...(signal ? { signal } : {}) },
        fetchImpl,
      )
      const parsed = wireCanvasListSchema.safeParse(body)
      if (!parsed.success) throw new WireProtocolError(`canvas list 形状不符: ${parsed.error.message}`)
      return parsed.data
    },

    async create(title, signal) {
      const body = await requestJson<unknown>(
        `${base}/canvases`,
        {
          method: 'POST',
          headers: { ...headers('application/json'), 'content-type': 'application/json' },
          body: JSON.stringify({ title }),
          ...(signal ? { signal } : {}),
        },
        fetchImpl,
      )
      const parsed = wireCanvasCreatedSchema.safeParse(body)
      if (!parsed.success) throw new WireProtocolError(`canvas created 形状不符: ${parsed.error.message}`)
      return parsed.data
    },

    async rename(canvasId, title, signal) {
      const body = await requestJson<unknown>(
        canvasUrl(canvasId),
        {
          method: 'PATCH',
          headers: { ...headers('application/json'), 'content-type': 'application/json' },
          body: JSON.stringify({ title }),
          ...(signal ? { signal } : {}),
        },
        fetchImpl,
      )
      const parsed = wireCanvasSummarySchema.safeParse(body)
      if (!parsed.success) throw new WireProtocolError(`canvas summary 形状不符: ${parsed.error.message}`)
      return parsed.data
    },

    async remove(canvasId, signal) {
      await requestJson<unknown>(
        canvasUrl(canvasId),
        { method: 'DELETE', headers: headers('application/json'), ...(signal ? { signal } : {}) },
        fetchImpl,
      )
    },
  }
}