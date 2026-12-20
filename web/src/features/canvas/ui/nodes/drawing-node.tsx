import type { JSX } from 'react'
import { Pencil } from 'lucide-react'
import { useT } from '@/i18n/react'
import { useNodeDrawing } from '../../hooks/use-node-drawing'
import { resolveDrawingEditor } from '../../model/engine'
import { parseDrawing } from '../../model/drawing'
import { labelKeyFor } from '../../model/registry'
import { selectFieldValue } from '../../model/selectors'
import { useCanvasPorts } from '../../hooks/use-canvas-ports'
import { useCanvasStore } from '../../model/store'
import type { CanvasNode, FieldValue } from '../../model/types'

/**
 * draw 节点内容体：SVG 折线 + 元素级指针落笔。
 * 指针逻辑在 `hooks/use-node-drawing.ts`，本组件只渲染 SVG、挂元素级回调；
 * 笔画经 `serializeDrawing` 存 `drawing` 字段、`parseDrawing` 读回。
 *
 * 默认引擎由 `drawing_engine` 策略经公开读轴注入会话端口；当前打包的自研 SVG
 * 折线编辑器是 excalidraw 分支。tldraw 编辑器本轮尚未打包依赖，落到占位回退：
 * 不改变已有笔画数据，仅在节点上标注待接入状态。
 */
// D-CANVAS-05 自研 SVG 折线，无图形编辑/多页/导出；drawing JSON 形状将来要版本化；见 docs/build/canvas-node-types-batch-2026-12-15.md §10
export function DrawingNode(props: {
  node: CanvasNode
  onCommitField: (nodeId: string, path: string, value: FieldValue) => void
}): JSX.Element {
  const t = useT()
  const { node, onCommitField } = props
  const { drawingEngine } = useCanvasPorts()
  const editorKind = resolveDrawingEditor(drawingEngine)
  const stored = useCanvasStore((state) => selectFieldValue(state, node.id, 'drawing'))
  const strokes = parseDrawing(typeof stored === 'string' ? stored : '')
  const locked = node.fields['locked'] === true

  const { activeStroke, onPointerDown, onPointerMove, onPointerUp, onPointerCancel } = useNodeDrawing({
    nodeId: node.id,
    strokes,
    locked,
    onCommitDrawing: (nodeId, value) => onCommitField(nodeId, 'drawing', value),
  })

  const allStrokes = activeStroke ? [...strokes, activeStroke] : strokes
  const isEmpty = strokes.length === 0 && activeStroke === null

  return (
    <div
      data-no-drag
      className="relative h-full w-full overflow-hidden"
      style={{
        backgroundImage: 'radial-gradient(circle, var(--canvas-node-stroke) 1px, transparent 1px)',
        backgroundSize: '18px 18px',
      }}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerUp}
      onPointerCancel={onPointerCancel}
    >
      <svg viewBox="0 0 1000 1000" preserveAspectRatio="none" className="absolute inset-0 h-full w-full">
        {allStrokes.map((stroke, index) => (
          <polyline
            key={index}
            points={stroke.map((point) => `${point.x},${point.y}`).join(' ')}
            fill="none"
            stroke="var(--canvas-node-text)"
            strokeWidth={2.5}
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        ))}
      </svg>

      {isEmpty ? (
        <div className="pointer-events-none absolute inset-0 grid place-items-center">
          <div className="flex flex-col items-center gap-2 rounded-[var(--r-lg)] border border-node-stroke bg-node px-4 py-3">
            <span className="grid size-10 place-items-center rounded-[var(--r-md)] border border-node-stroke bg-canvas-toolbar text-node-text">
              <Pencil size={20} aria-hidden />
            </span>
            <span className="text-[length:var(--fs-label)] font-medium text-node-muted">
              {t('canvas.node.empty.draw')}
            </span>
          </div>
        </div>
      ) : null}

      <div
        className="pointer-events-none absolute inset-x-0 bottom-0 flex h-12 items-end justify-between gap-3 px-4 pb-3 pt-12"
        style={{ background: 'linear-gradient(to top, var(--canvas-node-fill), transparent)' }}
      >
        <div className="min-w-0">
          <div className="truncate text-caption font-semibold text-node-text">
            {t(labelKeyFor(node.type))}
          </div>
          <div className="mt-0.5 text-[length:var(--fs-label)] text-node-muted">
            {editorKind === 'tldraw-pending'
              ? t('canvas.node.draw.engine.tldrawPending')
              : t('canvas.node.draw.strokes', { count: strokes.length })}
          </div>
        </div>
        <Pencil size={14} aria-hidden className="shrink-0 text-accent" />
      </div>
    </div>
  )
}
