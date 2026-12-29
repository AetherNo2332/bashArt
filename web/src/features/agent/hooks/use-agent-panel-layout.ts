import { useEffect, useRef, useState } from 'react'
import type { PointerEvent as ReactPointerEvent } from 'react'
import { useStore } from 'zustand'
import type { ViewportSize } from '@/foundation/device'
import { useDevice } from '@/shared/device/device-context'
import {
  changeFloatingRect,
  clampPanelWidth,
  defaultFloatingRect,
  keyboardSizeDelta,
  resolveArrowDirection,
  resolveLayoutKind,
  shouldInlineSidebar,
  type PanelLayoutKind,
} from '../model/layout'
import { useAgentStore, type AgentStoreApi } from '../model/store'
import type { PanelDocking } from '../model/types'

/**
 * 面板布局：三态尺寸（compact / docked / floating）、拖拽移动、四向缩放、键盘方向键调尺寸。
 * 视口订阅与指针 / 键盘监听只挂在本 hook；几何夹取规则在 model/layout 纯函数。
 */

type ResizeKind = 'dock' | 'north' | 'west' | 'northwest'

interface DragState {
  pointerId: number
  kind: 'move' | ResizeKind
  startX: number
  startY: number
  start: { left: number; top: number; width: number; height: number }
  dockWidth: number
}

const MIN_FLOAT_HEIGHT = 420

export interface AgentPanelLayout {
  compact: boolean
  kind: PanelLayoutKind
  width: number
  height: number
  floating: { left: number; top: number }
  sidebarInline: boolean
  dockMode: 'docked' | 'floating'
  setDockMode(mode: 'docked' | 'floating'): void
  onTitlePointerDown(event: ReactPointerEvent<HTMLDivElement>): void
  onResizePointerDown(event: ReactPointerEvent<HTMLDivElement>): void
}

const INTERACTIVE_TARGET = 'button, input, textarea, a, [role=button]'

export function useAgentPanelLayout(args: {
  docking: PanelDocking
  store?: AgentStoreApi
}): AgentPanelLayout {
  const layoutStore = args.store ?? useAgentStore
  const open = useStore(layoutStore, (state) => state.open)
  const dockMode = useStore(layoutStore, (state) => state.dockMode)
  const panelWidth = useStore(layoutStore, (state) => state.panelWidth)
  const panelHeight = useStore(layoutStore, (state) => state.panelHeight)
  const floating = useStore(layoutStore, (state) => state.floating)
  const setDockMode = useStore(layoutStore, (state) => state.setDockMode)
  const setPanelWidth = useStore(layoutStore, (state) => state.setPanelWidth)
  const setPanelHeight = useStore(layoutStore, (state) => state.setPanelHeight)
  const setFloating = useStore(layoutStore, (state) => state.setFloating)

  const device = useDevice()
  const [viewport, setViewport] = useState<ViewportSize>({ width: 0, height: 0 })
  const dragRef = useRef<DragState | null>(null)
  const rectInitializedRef = useRef(false)

  // 视口尺寸只在初始化与 resize 边界读一次并缓存；订阅更新缓存，不在指针 / 键盘热路径直读窗口。
  useEffect(() => {
    const update = () => setViewport(device.viewport.size())
    update()
    const unsubscribe = device.viewport.subscribeResize(update)
    return unsubscribe
  }, [device])

  // 视口测量后，把浮动默认几何写一次（未被用户拖拽过时）；避免初始贴左上角闪现。
  useEffect(() => {
    if (rectInitializedRef.current || viewport.width === 0 || viewport.height === 0) return
    rectInitializedRef.current = true
    const rect = defaultFloatingRect(viewport.width, viewport.height)
    setFloating({ left: rect.left, top: rect.top })
    setPanelWidth(rect.width)
    setPanelHeight(rect.height)
  }, [viewport, setFloating, setPanelWidth, setPanelHeight])

  const compact = viewport.width > 0 && viewport.width < 640
  const kind: PanelLayoutKind = compact
    ? 'compact'
    : resolveLayoutKind(viewport.width, args.docking, dockMode)

  // 收起面板时释放进行中的拖拽，避免指针捕获残留在隐藏面板上。
  useEffect(() => {
    if (open) return
    dragRef.current = null
  }, [open])

  // 指针移动与抬起监听挂在 window。
  useEffect(() => {
    const onPointerMove = (event: PointerEvent) => {
      const drag = dragRef.current
      if (!drag || drag.pointerId !== event.pointerId) return
      if (drag.kind === 'dock') {
        setPanelWidth(clampPanelWidth(drag.dockWidth - (event.clientX - drag.startX), viewport.width))
        return
      }
      const next = changeFloatingRect(
        drag.start,
        drag.kind,
        event.clientX - drag.startX,
        event.clientY - drag.startY,
        viewport.width,
        viewport.height,
      )
      setFloating({ left: next.left, top: next.top })
      setPanelWidth(next.width)
      setPanelHeight(next.height)
    }
    const onPointerUp = (event: PointerEvent) => {
      if (dragRef.current?.pointerId !== event.pointerId) return
      dragRef.current = null
    }
    window.addEventListener('pointermove', onPointerMove)
    window.addEventListener('pointerup', onPointerUp)
    window.addEventListener('pointercancel', onPointerUp)
    return () => {
      window.removeEventListener('pointermove', onPointerMove)
      window.removeEventListener('pointerup', onPointerUp)
      window.removeEventListener('pointercancel', onPointerUp)
    }
  }, [setFloating, setPanelWidth, setPanelHeight, viewport.width, viewport.height])

  // 键盘方向键调尺寸：左右调宽、上下调高；±10，Shift ±40；输入框 / 文本域内不接管。
  useEffect(() => {
    if (!open) return
    const onKeyDown = (event: KeyboardEvent) => {
      const resolved = resolveArrowDirection(event.key)
      if (!resolved) return
      const target = event.target
      if (target instanceof HTMLElement) {
        const tag = target.tagName.toLowerCase()
        if (tag === 'input' || tag === 'textarea' || target.isContentEditable) return
      }
      event.preventDefault()
      const delta = keyboardSizeDelta(resolved.direction, event.shiftKey)
      if (resolved.axis === 'width') {
        setPanelWidth(clampPanelWidth(panelWidth + delta, viewport.width))
      } else {
        const maxHeight = Math.max(MIN_FLOAT_HEIGHT, viewport.height - 24)
        setPanelHeight(Math.min(maxHeight, Math.max(MIN_FLOAT_HEIGHT, panelHeight + delta)))
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open, panelWidth, panelHeight, setPanelWidth, setPanelHeight, viewport.width, viewport.height])

  const currentRect = { left: floating.left, top: floating.top, width: panelWidth, height: panelHeight }

  const onTitlePointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (kind !== 'floating' || event.button !== 0 || !event.isPrimary) return
    const target = event.target as HTMLElement | null
    if (target?.closest(INTERACTIVE_TARGET)) return
    event.currentTarget.setPointerCapture(event.pointerId)
    dragRef.current = {
      pointerId: event.pointerId,
      kind: 'move',
      startX: event.clientX,
      startY: event.clientY,
      start: currentRect,
      dockWidth: panelWidth,
    }
  }

  const onResizePointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.button !== 0 || !event.isPrimary) return
    const target = event.target as HTMLElement | null
    const resize = target?.closest<HTMLElement>('[data-agent-resize]')
    const resizeKind = resize?.dataset.agentResize as ResizeKind | undefined
    if (!resizeKind) return
    if (kind === 'docked' && resizeKind !== 'dock') return
    if (kind !== 'floating' && resizeKind !== 'dock') return
    event.currentTarget.setPointerCapture(event.pointerId)
    dragRef.current = {
      pointerId: event.pointerId,
      kind: resizeKind,
      startX: event.clientX,
      startY: event.clientY,
      start: currentRect,
      dockWidth: panelWidth,
    }
  }

  return {
    compact,
    kind,
    width: panelWidth,
    height: panelHeight,
    floating,
    sidebarInline: shouldInlineSidebar(panelWidth, viewport.width),
    dockMode,
    setDockMode,
    onTitlePointerDown,
    onResizePointerDown,
  }
}
