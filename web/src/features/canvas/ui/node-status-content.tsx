import type { JSX } from 'react'
import {
  AlertCircle,
  CloudOff,
  FileQuestion,
  LoaderCircle,
  Lock,
  ShieldAlert,
  type LucideIcon,
} from 'lucide-react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { iconFor } from '../model/registry'
import type { CanvasNode, NodeType } from '../model/types'
import { nodeIcon } from './node-icon'

export type NodeStatusKind = 'loading' | 'error' | 'moderation' | 'offline' | 'empty' | 'unknown'

/** 空态文案按类型取声明 key；unknown 走单独分支（见下方 empty 默认分支）。 */
const EMPTY_LABEL_KEYS: Partial<Record<NodeType, MessageKey>> = {
  text: 'canvas.node.empty.text',
  image: 'canvas.node.empty.image',
  video: 'canvas.node.empty.video',
  audio: 'canvas.node.empty.audio',
  draw: 'canvas.node.empty.draw',
  frame: 'canvas.node.empty.frame',
  submap: 'canvas.node.empty.submap',
}

/** 运行态 → 状态分类；无运行态、类型已知时返回 null（走内容体渲染）。 */
export function inferNodeStatusKind(node: CanvasNode): NodeStatusKind | null {
  const status = typeof node.runtime['status'] === 'string' ? node.runtime['status'] : ''
  if (status === 'loading' || status === 'running') return 'loading'
  if (status === 'error') return 'error'
  if (node.runtime['moderation'] != null) return 'moderation'
  if (node.runtime['offline'] != null) return 'offline'
  if (node.type === 'unknown') return 'unknown'
  return null
}

export type NodeBadgeKind = 'loading' | 'error' | 'locked'

/**
 * 状态角标 chip（对齐老项目"节点角标"口径，recon B §3.3）：
 * 叠在内容体左上角，不替换内容体；生成中 / 失败优先走角标，
 * 审核 / 离线 / 未知类型 / 空态仍由 `NodeStatusContent` 占满内容体。
 * 配色只走语义 token，文案只复用既有 key。
 */
const BADGE_CONFIG: Readonly<
  Record<NodeBadgeKind, { icon: LucideIcon; className: string; spin?: boolean; labelKey: MessageKey }>
> = {
  loading: {
    icon: LoaderCircle,
    className: 'bg-info-soft text-info',
    spin: true,
    labelKey: 'canvas.node.loading',
  },
  error: {
    icon: AlertCircle,
    className: 'bg-danger-soft text-danger',
    labelKey: 'canvas.node.error',
  },
  locked: {
    icon: Lock,
    className: 'bg-line-subtle text-node-muted',
    labelKey: 'canvas.node.locked',
  },
}

export function NodeStatusBadge(props: { kind: NodeBadgeKind }): JSX.Element {
  const t = useT()
  const badge = BADGE_CONFIG[props.kind]
  const Icon = badge.icon
  return (
    <div
      className={`pointer-events-none absolute left-1.5 top-1.5 inline-flex items-center gap-1 rounded-full px-1.5 py-0.5 text-caption ${badge.className}`}
      title={t(badge.labelKey)}
    >
      <Icon size={12} aria-hidden className={badge.spin ? 'animate-spin' : undefined} />
      <span>{t(badge.labelKey)}</span>
    </div>
  )
}

function runtimeString(record: Record<string, unknown>, key: string): string {
  const value = record[key]
  return typeof value === 'string' ? value : ''
}

function runtimeNumber(record: Record<string, unknown>, key: string): number | null {
  const value = record[key]
  return typeof value === 'number' && Number.isFinite(value) ? value : null
}

/**
 * 节点状态内容：加载 / 失败 / 审核 / 离线 / 未知类型 / 空态。
 * 失败动作本轮全部 disabled（提交链路 G-01 未接），只展示缺口文案。
 */
export function NodeStatusContent(props: {
  node: CanvasNode
  kind?: NodeStatusKind
}): JSX.Element {
  const t = useT()
  const { node } = props
  const kind = props.kind ?? inferNodeStatusKind(node) ?? 'empty'

  let body: JSX.Element
  switch (kind) {
    case 'loading': {
      const stage =
        runtimeString(node.runtime, 'stage') ||
        (runtimeNumber(node.runtime, 'progress') !== null
          ? `${Math.round(runtimeNumber(node.runtime, 'progress') ?? 0)}%`
          : '')
      const elapsed = runtimeNumber(node.runtime, 'elapsed')
      body = (
        <>
          <LoaderCircle size={18} aria-hidden className="animate-spin text-node-muted" />
          <span className="text-caption text-node-text">{t('canvas.node.loading')}</span>
          {stage ? (
            <span className="text-[length:var(--node-badge-fs)] text-node-muted">
              {t('canvas.node.loading.stage', { stage })}
            </span>
          ) : null}
          {elapsed !== null ? (
            <span className="text-[length:var(--node-badge-fs)] text-node-muted">
              {t('canvas.node.loading.elapsed', { seconds: Math.round(elapsed) })}
            </span>
          ) : null}
        </>
      )
      break
    }
    case 'error': {
      const actions: ReadonlyArray<{ labelKey: MessageKey }> = [
        { labelKey: 'canvas.node.error.retry' },
        { labelKey: 'canvas.node.error.resave' },
        { labelKey: 'canvas.node.error.regen' },
      ]
      body = (
        <>
          <AlertCircle size={18} aria-hidden className="text-node-muted" />
          <span className="text-caption text-node-text">{t('canvas.node.error')}</span>
          <span className="flex flex-wrap items-center justify-center gap-1.5">
            {actions.map((action) => (
              <Button key={action.labelKey} size="sm" variant="ghost" disabled>
                {t(action.labelKey)}
              </Button>
            ))}
          </span>
          <span className="text-[length:var(--node-badge-fs)] text-node-muted">
            {t('canvas.dock.pending')}
          </span>
        </>
      )
      break
    }
    case 'moderation':
      body = (
        <>
          <ShieldAlert size={18} aria-hidden className="text-node-muted" />
          <span className="text-caption text-node-text">{t('canvas.node.moderation')}</span>
        </>
      )
      break
    case 'offline':
      body = (
        <>
          <CloudOff size={18} aria-hidden className="text-node-muted" />
          <span className="text-caption text-node-text">{t('canvas.node.offline')}</span>
        </>
      )
      break
    case 'unknown':
      body = (
        <>
          <FileQuestion size={18} aria-hidden className="text-node-muted" />
          <span className="text-caption text-node-text">{t('canvas.node.unknown')}</span>
          {node.rawType ? (
            <span className="truncate font-mono text-[length:var(--node-badge-fs)] text-node-muted">
              {node.rawType}
            </span>
          ) : null}
        </>
      )
      break
    case 'empty':
    default: {
      const Icon = nodeIcon(iconFor(node.type))
      const emptyLabel =
        node.type === 'unknown'
          ? t('canvas.node.unknown')
          : t(EMPTY_LABEL_KEYS[node.type] ?? 'canvas.node.empty.text')
      body = (
        <>
          <Icon size={18} aria-hidden className="text-node-muted" />
          <span className="text-caption text-node-muted">{emptyLabel}</span>
        </>
      )
      break
    }
  }

  return (
    <div className="flex h-full min-h-0 w-full flex-col items-center justify-center gap-2 p-3 text-center">
      {body}
    </div>
  )
}
