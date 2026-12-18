import type { JSX } from 'react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { iconFor, labelKeyFor } from '../model/registry'
import type { CanvasNode } from '../model/types'
import { nodeIcon } from './node-icon'

/**
 * 外置标题栏：渲染在节点**上方**（不占内容高度），24px 高。
 * 逆缩放保持屏显尺寸稳定（`--canvas-inv-scale` 由视口表面在帧内写，React 不参与）；
 * 远景隐藏阈值（`NODE_HEADER_MIN_SCALE`）由父层按视口提交位姿布尔订阅判定，
 * 不把完整 scale 传进内容层树。
 */
export function NodeHeader(props: {
  node: CanvasNode
  selected: boolean
}): JSX.Element {
  const t = useT()
  const { node, selected } = props

  const Icon = nodeIcon(iconFor(node.type))
  const tone = selected ? 'text-node-text' : 'text-node-muted'
  // D-DS-01：非选中降透明度走 token（老项目 0.78），组件不留字面量。
  const dim = selected ? '' : 'opacity-[var(--node-title-opacity-dim)]'

  return (
    <div
      className={cn('absolute bottom-full left-0 z-overlay flex h-6 items-center gap-1 overflow-hidden', dim)}
      style={{ transform: 'scale(var(--canvas-inv-scale, 1))', transformOrigin: 'left bottom' }}
    >
      <Icon size={12} strokeWidth={1.8} aria-hidden className={tone} />
      <span className={cn('truncate font-medium text-[length:var(--node-title-fs)]', tone)}>
        {t(labelKeyFor(node.type))}
      </span>
      {node.type === 'unknown' ? (
        <span className="truncate font-mono text-[length:var(--node-badge-fs)] text-node-muted">
          {node.rawType}
        </span>
      ) : null}
    </div>
  )
}
