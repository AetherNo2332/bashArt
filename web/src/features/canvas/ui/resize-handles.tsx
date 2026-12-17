import type { JSX } from 'react'
import { useT } from '@/i18n/react'
import type { NodeResizeApi, ResizeCorner } from '../hooks/use-node-resize'
import type { CanvasNode } from '../model/types'

interface HandleSpec {
  corner: ResizeCorner
  className: string
  cursor: string
}

/** 仅四角：命中区 28px、外偏 14px；无边缘手柄、无旋转手柄。 */
const HANDLES: ReadonlyArray<HandleSpec> = [
  { corner: 'nw', className: '-left-[14px] -top-[14px]', cursor: 'cursor-nwse-resize' },
  { corner: 'ne', className: '-right-[14px] -top-[14px]', cursor: 'cursor-nesw-resize' },
  { corner: 'sw', className: '-bottom-[14px] -left-[14px]', cursor: 'cursor-nesw-resize' },
  { corner: 'se', className: '-bottom-[14px] -right-[14px]', cursor: 'cursor-nwse-resize' },
]

export function ResizeHandles(props: {
  node: CanvasNode
  /**
   * 保留调用点签名（container-shell 不在本批写域）：手柄尺寸与缩放无关（屏显常数），
   * 不读取此值。
   */
  scale: number
  resize: NodeResizeApi
  hidden: boolean
}): JSX.Element | null {
  const t = useT()
  const { node, resize, hidden } = props
  const locked = node.fields['locked'] === true
  if (hidden || locked) return null

  return (
    <>
      {HANDLES.map(({ corner, className, cursor }) => (
        <div
          key={corner}
          data-resize-handle
          data-corner={corner}
          aria-label={t('canvas.resize.handle')}
          className={`absolute z-node-toolbar flex size-7 touch-none items-center justify-center ${className} ${cursor}`}
          onPointerDown={(event) => resize.onPointerDown(event, node, corner)}
          onMouseDown={(event) => event.stopPropagation()}
        >
          <span className="block size-2 rounded-xs border border-node-active bg-canvas-panel" />
        </div>
      ))}
    </>
  )
}
