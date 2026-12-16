import type { JSX } from 'react'
import { useT } from '@/i18n/react'
import { nodeIcon } from '../node-icon'
import type { CanvasNode, FieldValue } from '../../model/types'
import { EmptyState } from './empty-state'

/**
 * audio 节点内容体：有 `currentOutputId` 只显示"媒体预览待接入"；否则按类型空态。
 * 不联网、不拼 URL、不渲染播放器（资产接入见 G-05）。
 */
// D-CANVAS-02 媒体预览/播放未接，只显示 canvas.node.media.ready；见 docs/build/canvas-node-types-batch-2026-12-15.md §10
export function AudioNode(props: {
  node: CanvasNode
  onCommitField: (nodeId: string, path: string, value: FieldValue) => void
}): JSX.Element {
  const t = useT()
  const { node } = props
  const outputId = node.runtime['currentOutputId']
  const hasOutput = typeof outputId === 'string' && outputId !== ''

  if (hasOutput) {
    return (
      <div className="flex h-full min-h-0 items-center justify-center p-3 text-center">
        <span className="text-body text-node-muted">{t('canvas.node.media.ready')}</span>
      </div>
    )
  }

  return (
    <EmptyState
      icon={nodeIcon('audio')}
      label={t('canvas.node.empty.audio')}
      iconSize={28}
      iconClassName="opacity-35 text-node-muted"
      labelClassName="text-body text-node-muted"
    />
  )
}
