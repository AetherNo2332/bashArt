import {
  createCanvasHttpClient,
  WireProtocolError,
  type CanvasHttpClientOptions,
} from '@/services/api/canvas'
import { HttpError } from '@/services/api/http'
import type {
  CanvasCreateResult,
  CanvasLibraryFailureReason,
  CanvasSummary,
  CanvasWriteResult,
} from '../model/library'
import type { CanvasLibraryPorts } from '../model/ports'

/**
 * canvas 目录 HTTP 适配器：复用 `services/api/canvas` 线客户端，
 * 把 `/api/canvases` 的 CRUD 映射到 `CanvasLibraryPorts`。
 *
 * - 生产装配由 `CanvasSessionProvider` 注入；
 * - 失败统一翻译为 `CanvasLibraryFailureReason`，不伪造空成功。
 */

export interface HttpCanvasLibraryOptions extends CanvasHttpClientOptions {
  accountScope: string
  client?: ReturnType<typeof createCanvasHttpClient>
}

function mapFailureReason(error: unknown): CanvasLibraryFailureReason {
  if (error instanceof HttpError) {
    switch (error.status) {
      case 400:
      case 422:
        return 'invalid'
      case 401:
        return 'unauthenticated'
      case 403:
        return 'forbidden'
      case 404:
        return 'not_found'
      case 409:
        return 'conflict'
      case 503:
        return 'unavailable'
      default:
        return 'unknown'
    }
  }
  if (error instanceof WireProtocolError) return 'unknown'
  return 'unknown'
}

export function createCanvasHttpLibraryPorts(options: HttpCanvasLibraryOptions): CanvasLibraryPorts {
  const client = options.client ?? createCanvasHttpClient(options)

  return {
    status: 'ready',
    accountScope: options.accountScope,
    read: {
      async list(signal): Promise<CanvasSummary[]> {
        const result = await client.list(signal)
        return result.items.map((item) => ({
          id: item.id,
          title: item.title,
          nodeCount: item.nodeCount,
          createdAt: item.createdAt,
          updatedAt: item.updatedAt,
          ...(item.projectId !== undefined ? { projectId: item.projectId } : {}),
        }))
      },
    },
    command: {
      async create(title, signal): Promise<CanvasCreateResult> {
        const trimmed = title.trim()
        if (!trimmed) return { ok: false, reason: 'invalid' }
        try {
          const created = await client.create(trimmed, signal)
          return { ok: true, canvasId: created.canvasId }
        } catch (error) {
          return { ok: false, reason: mapFailureReason(error) }
        }
      },
      async rename(canvasId, title, signal): Promise<CanvasWriteResult> {
        const trimmed = title.trim()
        if (!trimmed) return { ok: false, reason: 'invalid' }
        try {
          await client.rename(canvasId, trimmed, signal)
          return { ok: true }
        } catch (error) {
          return { ok: false, reason: mapFailureReason(error) }
        }
      },
      async remove(canvasId, signal): Promise<CanvasWriteResult> {
        try {
          await client.remove(canvasId, signal)
          return { ok: true }
        } catch (error) {
          return { ok: false, reason: mapFailureReason(error) }
        }
      },
    },
  }
}
