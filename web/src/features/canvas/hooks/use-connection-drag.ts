import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type RefObject } from 'react'
import type { Point, PortSide } from '../model/connections'
import { draftPath, findSnapTarget, portAnchor, snapRadiusWorld } from '../model/connections'
import { nodeRect, screenToWorld } from '../model/geometry'
import { evaluateSlotBinding, type SlotBindingReason } from '../model/constraint-slots'
import { offeredKindOfType } from '../model/field-declarations'
import { useCanvasStore } from '../model/store'
import type { CanvasNode, Slot, SlotKind } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'
import { useFrameScheduler } from './use-frame-scheduler'

/**
 * 连线拖拽状态机：**连接 = 写目标节点 references 槽位**。
 *
 * - 端口 `pointerdown` 起拖：preventDefault / stopPropagation，记录 pointerId 与起点；
 * - window `pointermove` 只留最新候选指针，经共享帧调度器合帧；帧任务直写草稿 `<path d>`
 *   与端点圆坐标；吸附命中后跑本地预检（不逐帧提交、不发请求）；
 * - 松手：预检失败 → 清草稿、不构造 Command、调 `onReject(reason)`；预检通过 → 调 `onCommit`；
 *   落空白静默取消。
 * - 不写本地视觉边、不写 localforage；边均为槽位纯投影，不可选中、不可删除。
 *
 * 全局监听成对挂载卸载；本 hook 不持有兄弟节点实例，不碰 transport / 导出 / 快照。
 */

export interface ConnectionDraft {
  sourceNodeId: string
  side: PortSide
  free: Point
  targetNodeId: string | null
}

interface InternalDraft extends ConnectionDraft {
  /** 源端口锚点（世界坐标），起拖时锁定，草稿线起点。 */
  origin: Point
}

export interface ConnectionDraftSurface {
  pathRef: RefObject<SVGPathElement | null>
  startCircleRef: RefObject<SVGCircleElement | null>
  endCircleRef: RefObject<SVGCircleElement | null>
}

export interface ConnectionDragApi {
  isConnecting: boolean
  targetNodeId: string | null
  /** 非响应式：供 EdgeLayer 渲染期读取草稿源 / 目标节点做强调（不随帧提交 React）。 */
  draftSourceNodeId: string | null
  draftTargetNodeId: string | null
  /** 悬停候选不可落的预检原因；可落为 null。 */
  draftReason: SlotBindingReason | null
  surface: ConnectionDraftSurface
  onPortPointerDown(event: ReactPointerEvent<HTMLElement>, nodeId: string, side: PortSide): void
}

interface ConnectionDragArgs {
  controller: ViewportController
  origin: { left: number; top: number }
  /** 预检通过后提交：由页面接线到命令层（写 references 槽位）。 */
  onCommit(sourceNodeId: string, targetNodeId: string): void
  /** 预检失败：机器可读 reason，文案由页面经 messages 渲染期取译文。 */
  onReject(reason: SlotBindingReason): void
}

/** 帧任务在调度器里的注册键（一画布一个 job）。 */
const CONNECTION_SURFACE_TASK = 'connection-draft-surface'

function buildSlot(sourceNode: CanvasNode): Slot | null {
  const kind = offeredKindOfType(sourceNode.type)
  if (kind === undefined) return null
  const sourceTitle = sourceNode.fields['title'] ?? sourceNode.fields['content']
  return {
    kind: kind as SlotKind,
    label: typeof sourceTitle === 'string' ? sourceTitle : '',
    role: '',
    source: { type: 'node', nodeId: sourceNode.id },
  }
}

function evaluate(
  nodes: Record<string, CanvasNode>,
  source: CanvasNode,
  target: CanvasNode | undefined,
): { ok: boolean; reason: SlotBindingReason | null; slot: Slot | null } {
  const slot = buildSlot(source)
  if (slot === null) return { ok: false, reason: 'offered_kind_unknown', slot: null }
  const result = evaluateSlotBinding({
    source: { nodeId: source.id, type: source.type },
    target: target ? { nodeId: target.id, type: target.type, locked: target.fields['locked'] === true } : undefined,
    candidate: slot,
    targetSlots: target?.slots ?? {},
    graph: new Map(Object.entries(nodes).map(([id, node]) => [id, node.slots])),
  })
  return result.ok ? { ok: true, reason: null, slot } : { ok: false, reason: result.reason, slot }
}

export function useConnectionDrag(args: ConnectionDragArgs): ConnectionDragApi {
  const argsRef = useRef(args)
  argsRef.current = args

  const scheduler = useFrameScheduler()
  const [isConnecting, setIsConnecting] = useState(false)

  const draftRef = useRef<InternalDraft | null>(null)
  const pointerIdRef = useRef<number | null>(null)
  const pendingRef = useRef<{ x: number; y: number } | null>(null)
  const reasonRef = useRef<SlotBindingReason | null>(null)

  const pathRef = useRef<SVGPathElement | null>(null)
  const startCircleRef = useRef<SVGCircleElement | null>(null)
  const endCircleRef = useRef<SVGCircleElement | null>(null)

  const clearSurface = useCallback(() => {
    if (pathRef.current) {
      pathRef.current.setAttribute('d', '')
      pathRef.current.style.display = 'none'
    }
    if (startCircleRef.current) startCircleRef.current.style.display = 'none'
    if (endCircleRef.current) endCircleRef.current.style.display = 'none'
  }, [])

  const writeSurface = useCallback(() => {
    const current = draftRef.current
    const pending = pendingRef.current
    if (!current) return
    const { controller, origin } = argsRef.current
    const pose = controller.getPose()
    const free = pending
      ? screenToWorld(pose, origin, { clientX: pending.x, clientY: pending.y })
      : current.free
    const nodes = useCanvasStore.getState().document.nodes
    const targetNodeId = findSnapTarget(
      Object.values(nodes),
      free,
      snapRadiusWorld(pose.scale),
      current.sourceNodeId,
      current.side,
    )
    draftRef.current = { ...current, free, targetNodeId }

    // 悬停候选跑本地预检：可落高亮，不可落禁用并记录 reason；不提交、不发请求。
    const source = nodes[current.sourceNodeId]
    const target = targetNodeId ? nodes[targetNodeId] : undefined
    reasonRef.current = source && target ? evaluate(nodes, source, target).reason : null

    const d = draftPath(current.origin, free, current.side)
    const path = pathRef.current
    if (path) {
      path.setAttribute('d', d)
      path.style.display = ''
    }
    const start = startCircleRef.current
    if (start) {
      start.setAttribute('cx', String(current.origin.x))
      start.setAttribute('cy', String(current.origin.y))
      start.style.display = ''
    }
    const end = endCircleRef.current
    if (end) {
      end.setAttribute('cx', String(free.x))
      end.setAttribute('cy', String(free.y))
      end.style.display = ''
    }
  }, [])

  useEffect(() => {
    const unregister = scheduler.register(CONNECTION_SURFACE_TASK, writeSurface)
    return unregister
  }, [scheduler, writeSurface])

  const onPortPointerDown = useCallback(
    (event: ReactPointerEvent<HTMLElement>, nodeId: string, side: PortSide) => {
      if (event.button !== 0) return
      event.preventDefault()
      event.stopPropagation()
      const { controller, origin } = argsRef.current
      const node = useCanvasStore.getState().document.nodes[nodeId]
      if (!node) return
      const free = screenToWorld(controller.getPose(), origin, {
        clientX: event.clientX,
        clientY: event.clientY,
      })
      pointerIdRef.current = event.pointerId
      reasonRef.current = null
      draftRef.current = {
        sourceNodeId: nodeId,
        side,
        free,
        targetNodeId: null,
        origin: portAnchor(nodeRect(node), side),
      }
      pendingRef.current = null
      setIsConnecting(true)
      scheduler.invalidate()
    },
    [scheduler],
  )

  useEffect(() => {
    const onPointerMove = (event: PointerEvent) => {
      if (pointerIdRef.current !== event.pointerId) return
      pendingRef.current = { x: event.clientX, y: event.clientY }
      scheduler.invalidate()
    }

    const endDraft = (event: PointerEvent) => {
      if (pointerIdRef.current !== event.pointerId) return
      const current = draftRef.current
      pointerIdRef.current = null
      pendingRef.current = null
      draftRef.current = null
      setIsConnecting(false)
      clearSurface()
      if (!current) return

      // 落空白：静默取消，不构造命令。
      if (current.targetNodeId === null) return

      const nodes = useCanvasStore.getState().document.nodes
      const source = nodes[current.sourceNodeId]
      const target = nodes[current.targetNodeId]
      if (!source || !target) {
        argsRef.current.onReject('target_missing_or_deleted')
        return
      }
      const outcome = evaluate(nodes, source, target)
      if (!outcome.ok || outcome.reason !== null || !outcome.slot) {
        argsRef.current.onReject(outcome.reason ?? 'target_missing_or_deleted')
        return
      }
      argsRef.current.onCommit(source.id, target.id)
    }

    window.addEventListener('pointermove', onPointerMove)
    window.addEventListener('pointerup', endDraft)
    window.addEventListener('pointercancel', endDraft)
    return () => {
      window.removeEventListener('pointermove', onPointerMove)
      window.removeEventListener('pointerup', endDraft)
      window.removeEventListener('pointercancel', endDraft)
    }
  }, [scheduler, clearSurface])

  const current = draftRef.current

  return useMemo(
    () => ({
      isConnecting,
      targetNodeId: current?.targetNodeId ?? null,
      draftSourceNodeId: current?.sourceNodeId ?? null,
      draftTargetNodeId: current?.targetNodeId ?? null,
      draftReason: reasonRef.current,
      surface: { pathRef, startCircleRef, endCircleRef },
      onPortPointerDown,
    }),
    // draftRef / reasonRef 非响应式；随 isConnecting 状态变化时重算草稿端点快照。
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [isConnecting, onPortPointerDown],
  )
}
