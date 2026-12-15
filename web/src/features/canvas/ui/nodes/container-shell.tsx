import { useState, type JSX, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent } from 'react'
import { Frame, LayoutPanelTop } from 'lucide-react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import type { NodeResizeApi } from '../../hooks/use-node-resize'
import { ConnectionPort, type ConnectionChrome } from '../connection-port'
import { selectFieldValue } from '../../model/selectors'
import { useCanvasStore } from '../../model/store'
import type { CanvasNode, FieldValue } from '../../model/types'
import { ResizeHandles } from '../resize-handles'

/**
 * frame / submap 共用容器外壳：z-0 背板 + 36px 标题栏 + 虚线内容区。
 * 交互全部透传（拖拽 / 缩放 / 双击 / 右键），不复制手势逻辑、不做方位计算；
 * 不画折叠 chevron，不做嵌套 / 分组拖拽。
 */
export interface ContainerNodeProps {
  node: CanvasNode
  childCount: number
  selected: boolean
  scale: number
  locked: boolean
  geometry: { x: number; y: number; width: number; height: number }
  resize: NodeResizeApi
  connection: ConnectionChrome
  onPointerDown(event: ReactPointerEvent<HTMLElement>): void
  onPointerMove(event: ReactPointerEvent<HTMLElement>): void
  onPointerUp(event: ReactPointerEvent<HTMLElement>): void
  onDoubleClick(): void
  onContextMenu(event: ReactMouseEvent<HTMLElement>): void
  onCommitField(nodeId: string, path: string, value: FieldValue): void
}

interface ContainerShellProps extends ContainerNodeProps {
  variant: 'frame' | 'submap'
}

export function ContainerShell(props: ContainerShellProps): JSX.Element {
  const t = useT()
  const { node, childCount, selected, scale, locked, geometry, resize, connection, variant, onCommitField } = props
  const [hovered, setHovered] = useState(false)
  const portVisible = !connection.isConnecting && (hovered || selected || node.id === connection.targetNodeId)

  const title = useCanvasStore((state) => selectFieldValue(state, node.id, 'title'))
  const setDraft = useCanvasStore((state) => state.setDraft)
  const clearDraft = useCanvasStore((state) => state.clearDraft)
  const [editing, setEditing] = useState(false)
  const [draftTitle, setDraftTitle] = useState('')

  const countKey = variant === 'frame' ? 'canvas.node.frame.children' : 'canvas.node.submap.children'
  const emptyKey = variant === 'frame' ? 'canvas.node.empty.frame' : 'canvas.node.submap.pending'

  const startEdit = () => {
    if (locked) return
    setDraftTitle(typeof title === 'string' ? title : '')
    setEditing(true)
  }

  const commitEdit = () => {
    const draft = useCanvasStore.getState().drafts[`${node.id}:title`]
    if (draft) onCommitField(node.id, 'title', draft.value)
    setEditing(false)
  }

  const cancelEdit = () => {
    clearDraft(node.id, 'title')
    setEditing(false)
  }

  const TitleIcon = variant === 'frame' ? Frame : LayoutPanelTop

  return (
    <div
      data-node
      data-node-id={node.id}
      className={cn(
        'absolute z-0 flex flex-col overflow-hidden rounded-[var(--r-2xl)] border',
        selected
          ? 'border-[var(--canvas-frame-active-stroke)]'
          : 'border-[var(--canvas-frame-stroke)]',
      )}
      style={{
        left: geometry.x,
        top: geometry.y,
        width: geometry.width,
        height: geometry.height,
        background: 'var(--canvas-frame-fill)',
      }}
      onPointerDown={props.onPointerDown}
      onPointerMove={props.onPointerMove}
      onPointerUp={props.onPointerUp}
      onPointerCancel={props.onPointerUp}
      onPointerEnter={() => setHovered(true)}
      onPointerLeave={() => setHovered(false)}
      onDoubleClick={props.onDoubleClick}
      onContextMenu={props.onContextMenu}
    >
      <div className="pointer-events-auto absolute inset-x-0 top-0 z-10 flex h-9 items-center gap-2 px-2">
        <TitleIcon
          size={14}
          aria-hidden
          className={cn('shrink-0 text-node-muted', variant === 'submap' && 'opacity-60')}
        />
        {variant === 'frame' ? (
          editing ? (
            <input
              autoFocus
              value={draftTitle}
              onChange={(event) => {
                setDraftTitle(event.target.value)
                setDraft({
                  nodeId: node.id,
                  path: 'title',
                  value: event.target.value,
                  baseRevision: useCanvasStore.getState().document.revision,
                })
              }}
              onBlur={commitEdit}
              onKeyDown={(event) => {
                if (event.key === 'Enter') commitEdit()
                if (event.key === 'Escape') cancelEdit()
              }}
              className="h-7 min-w-0 flex-1 rounded border border-node-active bg-transparent px-2 text-body font-semibold text-node-text outline-none"
            />
          ) : (
            <button
              type="button"
              title={typeof title === 'string' ? title : ''}
              onDoubleClick={(event) => {
                event.stopPropagation()
                startEdit()
              }}
              className="min-w-0 truncate text-left text-body font-semibold text-node-text"
            >
              {typeof title === 'string' && title !== '' ? title : t('canvas.node.frame')}
            </button>
          )
        ) : (
          <span className="min-w-0 truncate text-body font-semibold text-node-text">
            {t('canvas.node.submap')}
          </span>
        )}
        <span className="ml-auto shrink-0 pr-1 text-[length:var(--fs-label)] tabular-nums text-node-muted">
          {t(countKey, { count: childCount })}
        </span>
      </div>

      <div className="absolute inset-x-2 bottom-2 top-9 rounded-[var(--r-md)] border border-dashed border-[var(--canvas-frame-stroke)]">
        {childCount === 0 ? (
          <div className="grid h-full place-items-center px-2">
            <span className="text-[length:var(--fs-label)] text-node-muted">{t(emptyKey)}</span>
          </div>
        ) : null}
      </div>

      <ResizeHandles node={node} scale={scale} resize={resize} hidden={!selected && !hovered} />
      <ConnectionPort
        side="target"
        nodeId={node.id}
        scale={scale}
        visible={portVisible}
        onPointerDown={connection.onPortPointerDown}
      />
      <ConnectionPort
        side="source"
        nodeId={node.id}
        scale={scale}
        visible={portVisible}
        onPointerDown={connection.onPortPointerDown}
      />
    </div>
  )
}
