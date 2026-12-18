import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { descriptorFor, type NodeTypeDescriptor } from '../model/registry'
import type { CanvasNode } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'
import { useFrameScheduler } from './use-frame-scheduler'

export type ResizeCorner = 'nw' | 'ne' | 'sw' | 'se'

export interface ResizeRect {
  x: number
  y: number
  width: number
  height: number
}

export interface NodeResizeApi {
  /** 手势期的本地预览矩形；无手势或不匹配节点时返回 null。 */
  previewFor(nodeId: string): ResizeRect | null
  resizing: boolean
  onPointerDown(event: React.PointerEvent<HTMLElement>, node: CanvasNode, corner: ResizeCorner): void
}

/** 帧任务在调度器里的注册键（一画布一个 job）。 */
const RESIZE_SURFACE_TASK = 'node-resize-surface'

interface ResizeSnapshot {
  x: number
  y: number
  width: number
  height: number
  minWidth: number
  minHeight: number
  /** 锁比例时的宽高比（width / height）；未锁为 undefined。 */
  ratio?: number
}

interface ResizeGesture {
  nodeId: string
  pointerId: number
  corner: ResizeCorner
  origin: { x: number; y: number }
  snapshot: ResizeSnapshot
  aborted: boolean
}

function readNumber(record: Record<string, unknown>, key: string, fallback: number): number {
  const value = record[key]
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) return parsed
  }
  return fallback
}

/** 比例锁：always 恒锁；toggle 用 `freeResize === true` 解锁（缺字段按锁）；never 自由。 */
function keepsAspectRatio(node: CanvasNode, descriptor: NodeTypeDescriptor | undefined): boolean {
  const mode = descriptor?.keepAspectRatio ?? 'never'
  if (mode === 'always') return true
  if (mode === 'never') return false
  return node.fields['freeResize'] !== true
}

/**
 * 节点缩放手势（视口/交互通道，设计 §3.1 / §5）。
 *
 * live 预览矩形放 ref；帧任务把几何直写到目标节点元素与浮动面板锚点，手势期不通知 React。
 * `pointerup` 一次 `commitFields`（现状不变）；`pointercancel` / `Escape` 中止并清理 DOM。
 */
export function useNodeResize(args: {
  controller: ViewportController
  onCommit: (nodeId: string, next: ResizeRect) => void
}): NodeResizeApi {
  const scheduler = useFrameScheduler()
  const [resizing, setResizing] = useState(false)

  const gestureRef = useRef<ResizeGesture | null>(null)
  const previewRef = useRef<ResizeRect | null>(null)
  const detachRef = useRef<(() => void) | null>(null)
  const nodeElRef = useRef<HTMLElement | null>(null)
  const panelElRef = useRef<HTMLElement | null>(null)
  const onCommitRef = useRef(args.onCommit)
  onCommitRef.current = args.onCommit
  const controllerRef = useRef(args.controller)
  controllerRef.current = args.controller

  const resolveNode = (nodeId: string): HTMLElement | null => {
    if (nodeElRef.current && nodeElRef.current.isConnected) return nodeElRef.current
    nodeElRef.current =
      typeof document !== 'undefined'
        ? (document.querySelector(`[data-node-id="${nodeId}"]`) as HTMLElement | null)
        : null
    return nodeElRef.current
  }

  const resolvePanel = (): HTMLElement | null => {
    if (panelElRef.current && panelElRef.current.isConnected) return panelElRef.current
    panelElRef.current =
      typeof document !== 'undefined'
        ? (document.querySelector('[data-node-panel]') as HTMLElement | null)
        : null
    return panelElRef.current
  }

  const writeGesture = useCallback(() => {
    const gesture = gestureRef.current
    if (!gesture) return
    const preview = previewRef.current
    const el = resolveNode(gesture.nodeId)
    if (el && preview) {
      el.style.left = `${preview.x}px`
      el.style.top = `${preview.y}px`
      el.style.width = `${preview.width}px`
      el.style.height = `${preview.height}px`
    }

    const panel = resolvePanel()
    if (!panel) return
    if (!preview) {
      panel.style.transform = ''
      return
    }
    const snap = gesture.snapshot
    const pose = controllerRef.current.getPose()
    panel.style.transform = `translate3d(${(preview.x - snap.x) * pose.scale}px, ${(preview.y - snap.y) * pose.scale}px, 0)`
  }, [])

  useEffect(() => {
    const job = () => writeGesture()
    const unregister = scheduler.register(RESIZE_SURFACE_TASK, job)
    return unregister
  }, [scheduler, writeGesture])

  const teardown = useCallback(() => {
    detachRef.current?.()
    detachRef.current = null
  }, [])

  useEffect(() => teardown, [teardown])

  const onPointerDown = useCallback(
    (event: React.PointerEvent<HTMLElement>, node: CanvasNode, corner: ResizeCorner) => {
      if (event.button !== 0) return
      if (node.fields['locked'] === true) return
      const scale = controllerRef.current.getPose().scale
      if (!(scale > 0) || !Number.isFinite(scale)) return
      event.stopPropagation()
      event.preventDefault()

      const descriptor = descriptorFor(node.type)
      const origin = { x: readNumber(node.fields, 'x', 0), y: readNumber(node.fields, 'y', 0) }
      const width = readNumber(node.fields, 'width', descriptor?.defaultWidth ?? 320)
      const height = readNumber(node.fields, 'height', descriptor?.defaultHeight ?? 168)
      const minWidth = descriptor?.minWidth ?? 220
      const minHeight = descriptor?.minHeight ?? 160
      const ratio =
        keepsAspectRatio(node, descriptor) && height > 0 && width > 0 ? width / height : undefined

      const gesture: ResizeGesture = {
        nodeId: node.id,
        pointerId: event.pointerId,
        corner,
        origin: { x: event.clientX, y: event.clientY },
        snapshot: { x: origin.x, y: origin.y, width, height, minWidth, minHeight, ratio },
        aborted: false,
      }
      gestureRef.current = gesture
      previewRef.current = { x: origin.x, y: origin.y, width, height }
      setResizing(true)

      const solve = (delta: { x: number; y: number }): ResizeRect => {
        const s = gesture.snapshot
        const sx = corner === 'nw' || corner === 'sw' ? -1 : 1
        const sy = corner === 'nw' || corner === 'ne' ? -1 : 1
        let nextWidth = Math.max(s.minWidth, s.width + sx * delta.x)
        let nextHeight = Math.max(s.minHeight, s.height + sy * delta.y)
        if (s.ratio !== undefined && Number.isFinite(s.ratio) && s.ratio > 0) {
          // 以指针主轴为准：横向手势定宽，纵向手势定高。
          const requestedHeight = Math.abs(delta.x) >= Math.abs(delta.y) ? nextWidth / s.ratio : nextHeight
          nextHeight = Math.max(s.minHeight, s.minWidth / s.ratio, requestedHeight)
          nextWidth = nextHeight * s.ratio
        }
        return {
          width: Math.round(nextWidth),
          height: Math.round(nextHeight),
          x: Math.round(s.x + (sx < 0 ? s.width - nextWidth : 0)),
          y: Math.round(s.y + (sy < 0 ? s.height - nextHeight : 0)),
        }
      }

      const finish = (committed: boolean) => {
        gesture.aborted = true
        teardown()
        gestureRef.current = null
        setResizing(false)
        const el = resolveNode(gesture.nodeId)
        if (el) {
          el.style.left = ''
          el.style.top = ''
          el.style.width = ''
          el.style.height = ''
        }
        const panel = resolvePanel()
        if (panel) panel.style.transform = ''
        if (committed && previewRef.current) {
          onCommitRef.current(gesture.nodeId, previewRef.current)
        }
        previewRef.current = null
      }

      const handleMove = (next: globalThis.PointerEvent) => {
        if (next.pointerId !== gesture.pointerId || gesture.aborted) return
        next.preventDefault()
        const liveScale = controllerRef.current.getPose().scale
        const safeScale = liveScale > 0 ? liveScale : 1
        const rect = solve({
          x: (next.clientX - gesture.origin.x) / safeScale,
          y: (next.clientY - gesture.origin.y) / safeScale,
        })
        previewRef.current = rect
        scheduler.invalidate()
      }
      const handleUp = (next: globalThis.PointerEvent) => {
        if (next.pointerId !== gesture.pointerId || gesture.aborted) return
        handleMove(next)
        finish(true)
      }
      const handleCancel = (next: globalThis.PointerEvent) => {
        if (next.pointerId === gesture.pointerId) finish(false)
      }
      const handleKey = (next: globalThis.KeyboardEvent) => {
        if (next.key === 'Escape') {
          next.preventDefault()
          finish(false)
        }
      }

      window.addEventListener('pointermove', handleMove)
      window.addEventListener('pointerup', handleUp)
      window.addEventListener('pointercancel', handleCancel)
      window.addEventListener('keydown', handleKey)
      detachRef.current = () => {
        window.removeEventListener('pointermove', handleMove)
        window.removeEventListener('pointerup', handleUp)
        window.removeEventListener('pointercancel', handleCancel)
        window.removeEventListener('keydown', handleKey)
      }
    },
    [scheduler, teardown],
  )

  const previewFor = useCallback(
    (nodeId: string): ResizeRect | null =>
      gestureRef.current?.nodeId === nodeId ? previewRef.current : null,
    [],
  )

  return useMemo(
    () => ({ previewFor, resizing, onPointerDown }),
    [previewFor, resizing, onPointerDown],
  )
}
