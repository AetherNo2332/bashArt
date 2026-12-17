import type { JSX, PointerEvent as ReactPointerEvent } from 'react'
import { cn } from '@/shared/ui/cn'
import { PORT_HANDLE_MIN_SIZE, PORT_HANDLE_SCALE_FACTOR, PORT_RAIL_SIZE, type PortSide } from '../model/connections'

/**
 * 节点左右端口按钮（视觉投影的起点 / 落点）。
 *
 * 对齐老 `ConnectionSideRail`（canvas-node.tsx:905-995）：
 * - 只有左右两侧；命中区 80 屏幕像素，与缩放无关；
 * - 内部加号圆 `max(20px, 8px / scale)`，远看不缩成亚像素点——逆缩放由 CSS 变量
 *   `--vp-inv-scale`（视口表面帧内写）驱动，手势期不再随 React 重渲染改尺寸；
 * - 显隐由外壳按 `!isConnecting && (hovered || selected || focusRelated)` 判定；
 * - `data-no-drag`：节点拖拽选择器已排除 button，端口按下不拖走节点。
 *
 * 本组件只呈现与转发指针事件；拖拽状态机在 `hooks/use-connection-drag.ts`。
 */

export type ConnectionPortHandler = (
  event: ReactPointerEvent<HTMLElement>,
  nodeId: string,
  side: PortSide,
) => void

export interface ConnectionChrome {
  isConnecting: boolean
  targetNodeId: string | null
  onPortPointerDown: ConnectionPortHandler
}

interface ConnectionPortProps {
  side: PortSide
  /**
   * 保留调用点签名（container-shell 不在本批写域）：尺寸已改由 `--vp-inv-scale` 驱动，
   * 不读取此值。
   */
  scale: number
  visible: boolean
  onPointerDown: ConnectionPortHandler
  nodeId: string
}

/** 加号圆屏显尺寸：`max(20px, 8px × invScale)`，与 `portHandleSize(scale)` 同口径。 */
const HANDLE_SIZE = `max(${PORT_HANDLE_MIN_SIZE}px, ${PORT_HANDLE_SCALE_FACTOR}px * var(--vp-inv-scale, 1))`

export function ConnectionPort(props: ConnectionPortProps): JSX.Element {
  const { side, visible, onPointerDown, nodeId } = props
  return (
    <button
      type="button"
      data-no-drag
      data-canvas-connection-rail={side}
      aria-hidden
      tabIndex={-1}
      className={cn(
        'group pointer-events-auto absolute top-1/2 z-node-active flex -translate-y-1/2 items-center justify-center touch-none cursor-crosshair rounded-full outline-none transition-opacity duration-150',
        visible ? 'opacity-100' : 'opacity-0',
      )}
      style={{
        width: PORT_RAIL_SIZE,
        height: `min(100%, ${PORT_RAIL_SIZE}px)`,
        ...(side === 'target' ? { right: '100%' } : { left: '100%' }),
      }}
      onPointerDown={(event) => onPointerDown(event, nodeId, side)}
    >
      <span
        className="absolute left-1/2 top-1/2 block -translate-x-1/2 -translate-y-1/2"
        style={{ width: HANDLE_SIZE, height: HANDLE_SIZE }}
      >
        <svg aria-hidden viewBox="0 0 20 20" className="block size-full">
          <circle cx="10" cy="10" r="9.35" fill="var(--canvas-node-fill)" />
          <circle
            cx="10"
            cy="10"
            r="9.35"
            fill="none"
            stroke="var(--canvas-node-active-stroke)"
            strokeWidth="1.2"
          />
          <path
            d="M10 6.5v7M6.5 10h7"
            fill="none"
            stroke="var(--canvas-node-active-stroke)"
            strokeWidth="1.5"
            strokeLinecap="round"
          />
        </svg>
      </span>
    </button>
  )
}