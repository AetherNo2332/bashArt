import {
  CanvasTransportError,
  isWritableField,
  parseNodeType,
  resolveDefault,
  toCursor,
  type CanvasNode,
  type CanvasTransport,
  type CanvasView,
  type ChangeBatch,
  type ChangeOp,
  type Command,
  type FieldRecord,
  type HeadInfo,
  type Receipt,
  type ReceiptConflict,
} from '@/features/canvas'

/**
 * 开发期 fake：实现与真实适配层同一个 `CanvasTransport` 端口。
 *
 * 它不是"后端已实现"的证据，只证明前端接线形状与内核不变量：
 * - opId 幂等：同 opId 同体重放返回原回执，且不再发事件；
 * - 同字段并发：LWW 覆盖（不拒绝），被覆盖方拿到 `superseded`；
 * - 结构冲突：写已删节点 → `entity_deleted`；写运行域 / 未声明字段 → `invalid_command`；
 * - 订阅是安装唯一权威：回执 changes 只是 ACK，事件经订阅回放；
 * - 游标失效不静默重放：找不到游标就从当前 head 之后开始。
 *
 * 只在 `import.meta.env.DEV` 分支里动态 import，生产构建不含该 chunk。
 */

interface FakeCanvasState {
  revision: number
  nodes: Map<string, CanvasNode>
  fieldVersions: Map<string, number>
  receipts: Map<string, { fingerprint: string; receipt: Receipt }>
  log: ChangeBatch[]
  subscribers: Set<(batch: ChangeBatch) => void>
}

function stableStringify(value: unknown): string {
  if (value === null || typeof value !== 'object') return JSON.stringify(value)
  if (Array.isArray(value)) return `[${value.map(stableStringify).join(',')}]`
  const entries = Object.entries(value as Record<string, unknown>).sort(([a], [b]) =>
    a.localeCompare(b),
  )
  return `{${entries.map(([key, item]) => `${JSON.stringify(key)}:${stableStringify(item)}`).join(',')}}`
}

function cloneNode(node: CanvasNode): CanvasNode {
  return {
    ...node,
    fields: { ...node.fields },
    settings: { ...node.settings },
    runtime: { ...node.runtime },
    slots: { ...node.slots },
  }
}

export function createFakeCanvasTransport(): CanvasTransport {
  const canvases = new Map<string, FakeCanvasState>()

  const canvasOf = (canvasId: string): FakeCanvasState => {
    let state = canvases.get(canvasId)
    if (!state) {
      state = {
        revision: 0,
        nodes: new Map(),
        fieldVersions: new Map(),
        receipts: new Map(),
        log: [],
        subscribers: new Set(),
      }
      canvases.set(canvasId, state)
    }
    return state
  }

  const emit = (state: FakeCanvasState, batch: ChangeBatch) => {
    state.log.push(batch)
    for (const subscriber of state.subscribers) subscriber(batch)
  }

  return {
    async read(canvasId): Promise<CanvasView> {
      const state = canvasOf(canvasId)
      return {
        canvasId,
        revision: state.revision,
        nodes: [...state.nodes.values()].map(cloneNode),
        edges: [],
      }
    },

    async head(canvasId): Promise<HeadInfo> {
      return { revision: canvasOf(canvasId).revision }
    },

    async apply(canvasId, command: Command): Promise<Receipt> {
      const state = canvasOf(canvasId)
      const fingerprint = stableStringify(command)
      const cached = state.receipts.get(command.opId)
      if (cached) {
        if (cached.fingerprint !== fingerprint) {
          throw new CanvasTransportError('operation_id_reused', 'opId reused with another body')
        }
        return cached.receipt
      }
      if ('edges' in (command as unknown as Record<string, unknown>)) {
        throw new CanvasTransportError('invalid_command', 'write surface rejects edges')
      }

      const revision = state.revision + 1
      const nodes = new Map(state.nodes)
      const fieldVersions = new Map(state.fieldVersions)
      const conflicts: ReceiptConflict[] = []
      const fieldsByNode = new Map<string, FieldRecord>()
      const deletes: string[] = []
      const creates: Array<{ nodeId: string; type: string; fields: FieldRecord; scopeId: string | null }> = []

      for (const create of command.creates) {
        const type = parseNodeType(create.type)
        if (type === 'unknown') {
          throw new CanvasTransportError('invalid_command', `unknown node type ${create.type}`)
        }
        // 对齐真后端 write.newNodeID（n_ + crypto/rand 16 字节 hex）：id 不可复用，
        // 否则删建 / 重建会话后自增 id 会命中 localforage 里的旧视觉边（见 04 §5.3）。
        const nodeId = `n_${crypto.randomUUID().replace(/-/g, '')}`
        const fields: FieldRecord = {
          x: resolveDefault(type, 'x'),
          y: resolveDefault(type, 'y'),
          width: resolveDefault(type, 'width'),
          height: resolveDefault(type, 'height'),
          locked: resolveDefault(type, 'locked'),
          ...create.fields,
        }
        for (const key of Object.keys(fields)) fieldVersions.set(`${nodeId}:${key}`, 1)
        nodes.set(nodeId, {
          id: nodeId,
          type,
          rawType: create.type,
          scopeId: create.scopeId ?? null,
          version: 1,
          fields,
          settings: {},
          runtime: {},
          slots: {},
        })
        creates.push({ nodeId, type, fields, scopeId: create.scopeId ?? null })
      }

      for (const write of command.fieldWrites) {
        const node = nodes.get(write.nodeId)
        if (!node) {
          throw new CanvasTransportError('entity_deleted', `node ${write.nodeId} is gone`, {
            nodeId: write.nodeId,
            path: write.path,
          })
        }
        if (!isWritableField(node.type, write.path, command.surface)) {
          throw new CanvasTransportError(
            'invalid_command',
            `field ${write.path} is not writable by ${command.surface}`,
            { nodeId: write.nodeId, path: write.path },
          )
        }
        const key = `${write.nodeId}:${write.path}`
        const currentVersion = fieldVersions.get(key) ?? 0
        const baseVersion = write.baseVersion ?? 0
        if (currentVersion > 0 && baseVersion < currentVersion) {
          conflicts.push({
            type: 'superseded',
            nodeId: write.nodeId,
            path: write.path,
            serverVersion: currentVersion,
            clientBaseVersion: baseVersion,
          })
        }
        const fields = { ...node.fields }
        if (write.op === 'unset') delete fields[write.path]
        else fields[write.path] = write.value ?? null
        // 字段版本跟节点自身 version 同源（客户端 `baseVersion` 就是节点 version），
        // 不能拿画布 revision 当字段版本，否则后建的节点每次写入都会被判 superseded。
        const nextVersion = node.version + 1
        fieldVersions.set(key, nextVersion)
        nodes.set(write.nodeId, { ...node, version: nextVersion, fields })
        const collected = fieldsByNode.get(write.nodeId) ?? {}
        collected[write.path] = write.op === 'unset' ? null : (write.value ?? null)
        fieldsByNode.set(write.nodeId, collected)
      }

      for (const nodeId of command.deletes) {
        if (!nodes.has(nodeId)) continue
        nodes.delete(nodeId)
        for (const key of [...fieldVersions.keys()]) {
          if (key.startsWith(`${nodeId}:`)) fieldVersions.delete(key)
        }
        deletes.push(nodeId)
      }

      state.nodes = nodes
      state.fieldVersions = fieldVersions
      state.revision = revision

      const ops: ChangeOp[] = [
        ...creates.map<ChangeOp>((create) => ({
          type: 'node.upsert',
          nodeId: create.nodeId,
          nodeType: parseNodeType(create.type),
          version: 1,
          scopeId: create.scopeId,
          fields: create.fields,
        })),
        ...[...fieldsByNode.entries()].map<ChangeOp>(([nodeId, fields]) => ({
          type: 'node.upsert',
          nodeId,
          fields,
          ...(nodes.get(nodeId) ? { version: nodes.get(nodeId)?.version } : {}),
        })),
        ...deletes.map<ChangeOp>((nodeId) => ({ type: 'node.delete', nodeId })),
      ]

      const receipt: Receipt = { revision, changes: ops, conflicts }
      state.receipts.set(command.opId, { fingerprint, receipt })
      emit(state, {
        cursor: toCursor(`r${revision}`),
        revision,
        final: true,
        surface: command.surface,
        ops,
      })
      return receipt
    },

    async *changes(
      canvasId: string,
      cursor: string | null,
      signal: AbortSignal,
    ): AsyncIterable<ChangeBatch> {
      const state = canvasOf(canvasId)
      const queue: ChangeBatch[] = []
      let wake: (() => void) | null = null
      const listener = (batch: ChangeBatch) => {
        queue.push(batch)
        wake?.()
        wake = null
      }
      state.subscribers.add(listener)
      try {
        if (cursor !== null) {
          const index = state.log.findIndex((batch) => batch.cursor === cursor)
          // 游标失效不从头重放：从当前 head 之后开始（冷启动语义由调用方用 read 补快照）。
          const start = index === -1 ? state.log.length : index + 1
          for (const batch of state.log.slice(start)) {
            if (signal.aborted) return
            yield batch
          }
        }
        while (!signal.aborted) {
          if (queue.length === 0) {
            await new Promise<void>((resolve) => {
              wake = resolve
              signal.addEventListener('abort', () => resolve(), { once: true })
            })
          }
          while (queue.length > 0) {
            const batch = queue.shift()
            if (batch) yield batch
          }
        }
      } finally {
        state.subscribers.delete(listener)
      }
    },
  }
}