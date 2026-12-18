import { createBrowserLocalKvPort } from '@/foundation/storage/browser-storage'
import type {
  CanvasLibraryCommandPort,
  CanvasLibraryPorts,
  CanvasLibraryReadPort,
  CanvasSummary,
  CanvasTransport,
} from '@/features/canvas'

/**
 * 开发期 fake：画布目录端口，与真实 `CanvasLibraryPorts` 同形状。
 *
 * 只在 `import.meta.env.DEV` 分支动态 import；元数据持久化到本机 localStorage，
 * 节点数从与编辑器同一个 `CanvasTransport` 读取，列表与 fake 编辑器同源。
 * 它不是"后端已实现"的证据，只证明装配形状与接线不变量。
 */

const STORAGE_PREFIX = 'canvas.library.v1'

interface StoredEntry {
  id: string
  title: string
  nodeCount: number
  createdAt: string
  updatedAt: string
  projectId?: string | null
}

function storageKey(accountScope: string): string {
  return `${STORAGE_PREFIX}:${accountScope}`
}

function seedEntry(): StoredEntry {
  const now = new Date().toISOString()
  return {
    id: 'demo-canvas',
    title: 'Demo Canvas',
    nodeCount: 0,
    createdAt: now,
    updatedAt: now,
    projectId: null,
  }
}

function sanitizeEntry(raw: unknown): StoredEntry | null {
  if (typeof raw !== 'object' || raw === null) return null
  const record = raw as Record<string, unknown>
  if (typeof record.id !== 'string' || typeof record.title !== 'string') return null
  const iso = () => new Date().toISOString()
  return {
    id: record.id,
    title: record.title,
    nodeCount: typeof record.nodeCount === 'number' ? record.nodeCount : 0,
    createdAt: typeof record.createdAt === 'string' ? record.createdAt : iso(),
    updatedAt: typeof record.updatedAt === 'string' ? record.updatedAt : iso(),
    projectId: typeof record.projectId === 'string' ? record.projectId : null,
  }
}

export function createFakeCanvasLibraryPorts(
  transport: CanvasTransport,
  accountScope: string,
): CanvasLibraryPorts {
  const kv = createBrowserLocalKvPort()
  const key = storageKey(accountScope)

  function loadEntries(): StoredEntry[] {
    const raw = kv.get(key)
    if (raw === null) return [seedEntry()]
    let parsed: unknown
    try {
      parsed = JSON.parse(raw)
    } catch {
      return [seedEntry()]
    }
    if (!Array.isArray(parsed)) return [seedEntry()]
    return parsed
      .map(sanitizeEntry)
      .filter((entry): entry is StoredEntry => entry !== null)
  }

  function saveEntries(entries: StoredEntry[]): void {
    kv.set(key, JSON.stringify(entries))
  }

  function aborted(signal?: AbortSignal): boolean {
    return signal?.aborted === true
  }

  const read: CanvasLibraryReadPort = {
    async list(signal?: AbortSignal): Promise<CanvasSummary[]> {
      if (aborted(signal)) return []
      const entries = loadEntries()
      return Promise.all(
        entries.map(async (entry): Promise<CanvasSummary> => {
          let nodeCount = entry.nodeCount
          try {
            const view = await transport.read(entry.id, signal)
            nodeCount = view.nodes.length
          } catch {
            // 单条目读取失败：保留条目，nodeCount 回退已存值（再回退 0）。
          }
          return {
            id: entry.id,
            title: entry.title,
            nodeCount,
            createdAt: entry.createdAt,
            updatedAt: entry.updatedAt,
            projectId: entry.projectId,
          }
        }),
      )
    },
  }

  const command: CanvasLibraryCommandPort = {
    async create(title, signal) {
      if (aborted(signal)) return { ok: false, reason: 'unknown' }
      const trimmed = title.trim()
      if (trimmed === '') return { ok: false, reason: 'invalid' }
      const now = new Date().toISOString()
      const id = `c_${crypto.randomUUID().replace(/-/g, '').slice(0, 12)}`
      const entries = loadEntries()
      entries.push({
        id,
        title: trimmed,
        nodeCount: 0,
        createdAt: now,
        updatedAt: now,
        projectId: null,
      })
      saveEntries(entries)
      return { ok: true, canvasId: id }
    },

    async rename(canvasId, title, signal) {
      if (aborted(signal)) return { ok: false, reason: 'unknown' }
      const trimmed = title.trim()
      if (trimmed === '') return { ok: false, reason: 'invalid' }
      const entries = loadEntries()
      const index = entries.findIndex((entry) => entry.id === canvasId)
      if (index === -1) return { ok: false, reason: 'not_found' }
      const next = entries[index]!
      entries[index] = { ...next, title: trimmed, updatedAt: new Date().toISOString() }
      saveEntries(entries)
      return { ok: true }
    },

    async remove(canvasId, signal) {
      if (aborted(signal)) return { ok: false, reason: 'unknown' }
      const entries = loadEntries()
      const index = entries.findIndex((entry) => entry.id === canvasId)
      if (index === -1) return { ok: false, reason: 'not_found' }
      entries.splice(index, 1)
      saveEntries(entries)
      return { ok: true }
    },
  }

  return { status: 'ready', accountScope, read, command }
}
