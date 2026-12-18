import { useCallback, useMemo } from 'react'
import { mapTransportError } from '../api/http-transport'
import {
  addSlotCommand,
  CommandBuildError,
  createNodeCommand,
  createTextNodeCommand,
  deleteNodesCommand,
  moveNodesCommand,
  setFieldCommand,
  setFieldsCommand,
  unsetFieldCommand,
  type CommandContext,
  type NodePlacement,
  type TextNodePlacement,
} from '../model/commands'
import { offeredKindOfType } from '../model/field-declarations'
import type { CanvasSessionPorts } from '../model/ports'
import { useCanvasStore } from '../model/store'
import type { Command, FieldValue, KnownNodeType, Slot, SlotKind } from '../model/types'

/**
 * 命令构造 + 提交。
 * - OpID 在构造时生成一次，重试复用同一 Command（服务端幂等）；
 * - baseRevision 每次从 store 现取，不缓存、不写死。
 */
export function useCanvasCommands(canvasId: string, ports: CanvasSessionPorts) {
  const context = useMemo<CommandContext>(
    () => ({
      clock: ports.clock,
      baseRevision: () => useCanvasStore.getState().document.revision,
      nodeOf: (nodeId) => {
        const node = useCanvasStore.getState().document.nodes[nodeId]
        return node ? { type: node.type, version: node.version } : undefined
      },
    }),
    [ports],
  )

  const submit = useCallback(
    async (command: Command): Promise<boolean> => {
      const store = useCanvasStore.getState()
      store.beginPending(command, ports.clock.now())
      try {
        const receipt = await ports.transport.apply(canvasId, command)
        useCanvasStore.getState().applyReceipt(command, receipt, ports.clock.now())
        return true
      } catch (error) {
        const mapped = mapTransportError(error)
        const state = useCanvasStore.getState()
        const firstWrite = command.fieldWrites[0]
        const path = mapped.path ?? firstWrite?.path
        state.failPending(command.opId, mapped.message)
        if (mapped.reason !== 'unknown') {
          state.pushConflict(
            {
              kind: 'blocked',
              nodeId: mapped.nodeId ?? firstWrite?.nodeId ?? command.deletes[0] ?? '',
              ...(path === undefined ? {} : { path }),
              reason: mapped.reason,
            },
            ports.clock.now(),
          )
        }
        return false
      }
    },
    [canvasId, ports],
  )

  const guard = useCallback((build: () => Command): Command | null => {
    try {
      return build()
    } catch (error) {
      const message = error instanceof CommandBuildError ? error.message : String(error)
      useCanvasStore.getState().setStatus('error', message)
      return null
    }
  }, [])

  const createTextNode = useCallback(
    (placement: TextNodePlacement): void => {
      const command = guard(() => createTextNodeCommand(context, placement))
      if (command) void submit(command)
    },
    [context, guard, submit],
  )

  /** 任意已注册类型（本轮 text / image）：菜单、双击、右键三处共用这一条入口。 */
  const createNode = useCallback(
    (type: KnownNodeType, placement: NodePlacement): void => {
      const command = guard(() => createNodeCommand(context, type, placement))
      if (command) void submit(command)
    },
    [context, guard, submit],
  )

  /** 一次拖拽 = 一条命令；多节点同时落位。 */
  const moveNodes = useCallback(
    (moves: ReadonlyArray<{ nodeId: string; x: number; y: number }>): void => {
      const command = guard(() => moveNodesCommand(context, moves))
      if (!command) return
      for (const write of command.fieldWrites) {
        useCanvasStore.getState().setDraft({
          nodeId: write.nodeId,
          path: write.path,
          value: write.value ?? null,
          baseRevision: command.baseRevision,
          committedOpId: command.opId,
        })
      }
      void submit(command)
    },
    [context, guard, submit],
  )

  const commitField = useCallback(
    (nodeId: string, path: string, value: FieldValue): void => {
      const command = guard(() => setFieldCommand(context, nodeId, path, value))
      if (!command) return
      useCanvasStore.getState().setDraft({
        nodeId,
        path,
        value,
        baseRevision: command.baseRevision,
        committedOpId: command.opId,
      })
      void submit(command)
    },
    [context, guard, submit],
  )

  const commitFields = useCallback(
    (nodeId: string, values: Record<string, FieldValue>): void => {
      const command = guard(() => setFieldsCommand(context, nodeId, values))
      if (!command) return
      for (const [path, value] of Object.entries(values)) {
        useCanvasStore.getState().setDraft({
          nodeId,
          path,
          value,
          baseRevision: command.baseRevision,
          committedOpId: command.opId,
        })
      }
      void submit(command)
    },
    [context, guard, submit],
  )

  const clearField = useCallback(
    (nodeId: string, path: string): void => {
      const command = guard(() => unsetFieldCommand(context, nodeId, path))
      if (command) void submit(command)
    },
    [context, guard, submit],
  )

  const deleteNodes = useCallback(
    (nodeIds: readonly string[]): void => {
      const command = guard(() => deleteNodesCommand(context, nodeIds))
      if (!command) return
      for (const nodeId of command.deletes) useCanvasStore.getState().clearNodeDrafts(nodeId)
      void submit(command)
    },
    [context, guard, submit],
  )

  /** 连线 = 写目标节点 references 槽位（预检由连接拖拽 hook 完成）。 */
  const connectSlot = useCallback(
    (sourceNodeId: string, targetNodeId: string): void => {
      const state = useCanvasStore.getState()
      const source = state.document.nodes[sourceNodeId]
      const target = state.document.nodes[targetNodeId]
      if (!source || !target) return
      const kind = offeredKindOfType(source.type)
      if (kind === undefined) return
      const sourceTitle = source.fields['title'] ?? source.fields['content']
      const slot: Slot = {
        kind: kind as SlotKind,
        label: typeof sourceTitle === 'string' ? sourceTitle : '',
        role: '',
        source: { type: 'node', nodeId: sourceNodeId },
      }
      const slotId = `slot:${context.clock.newOpId()}`
      const command = guard(() => addSlotCommand(context, targetNodeId, slotId, slot, target.slots))
      if (!command) return
      useCanvasStore.getState().setDraft({
        nodeId: targetNodeId,
        path: 'references',
        value: command.fieldWrites[0]?.value ?? null,
        baseRevision: command.baseRevision,
        committedOpId: command.opId,
      })
      void submit(command)
    },
    [context, guard, submit],
  )

  const retryFailed = useCallback(
    (opId: string): void => {
      const command = useCanvasStore.getState().failedOps[opId]
      if (!command) return
      void submit(command)
    },
    [submit],
  )

  return useMemo(
    () => ({
      submit,
      createNode,
      createTextNode,
      moveNodes,
      commitField,
      commitFields,
      clearField,
      deleteNodes,
      connectSlot,
      retryFailed,
    }),
    [submit, createNode, createTextNode, moveNodes, commitField, commitFields, clearField, deleteNodes, connectSlot, retryFailed],
  )
}