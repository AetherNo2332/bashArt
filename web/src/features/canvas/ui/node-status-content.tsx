import type { JSX } from 'react'
import {
  AlertCircle,
  Check,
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
import {
  BADGE_CONFIG,
  BADGE_MOTION,
  emptyLabelKeyFor,
  inferNodeStatusKind,
  type NodeBadgeIconName,
  type NodeBadgeKind,
  type NodeStatusKind,
} from '../model/node-status'
import type { CanvasNode } from '../model/types'
import { nodeIcon } from './node-icon'

/**
 * 角标图标语义名 → lucide 图标（与 ui/node-icon.ts 同形：model 只给名字，组件在这解析）。
 */
const BADGE_ICONS: Record<NodeBadgeIconName, LucideIcon> = {
  'alert-circle': AlertCircle,
  check: Check,
  lock: Lock,
}

/**
 * 状态角标 chip（对齐老 `NodeStatusBadge` + `.canvas-node-status-chip`，globals.css:14424-14488）：
 * 叠在内容体左上角 6px（`left-1.5 top-1.5`），pill 形（`rounded-full`），不替换内容体。
 * - loading：6px 圆点 + 1.4s 脉冲（`bc-node-badge-pulse`，opacity .35↔1）；
 * - success：实心成功色填充 + 2.4s 入场/退场（`bc-node-badge-done`）；
 * - error / locked：图标 + 文案，无动效。
 * 配色只走语义 token，文案只复用既有 key；动效真源在 styles.css，本组件只引用全局类。
 */
export function NodeStatusBadge(props: { kind: NodeBadgeKind }): JSX.Element {
  const t = useT()
  const badge = BADGE_CONFIG[props.kind]
  const Icon = badge.icon ? BADGE_ICONS[badge.icon] : undefined
  const motion = props.kind === 'loading' || props.kind === 'success' ? BADGE_MOTION[props.kind] : undefined
  const chipMotion = props.kind === 'success' && motion ? ` ${motion.className}` : ''
  const dotMotion = props.kind === 'loading' && motion ? ` ${motion.className}` : ''
  return (
    <div
      className={`pointer-events-none absolute left-1.5 top-1.5 inline-flex items-center gap-1 rounded-full px-1.5 py-0.5 text-caption ${badge.className}${chipMotion}`}
      title={t(badge.labelKey)}
    >
      {badge.shape === 'dot' ? (
        <span aria-hidden className={`size-1.5 rounded-full bg-current${dotMotion}`} />
      ) : Icon ? (
        <Icon size={12} aria-hidden strokeWidth={props.kind === 'success' ? 2.5 : 2} />
      ) : null}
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
      body = (
        <>
          <Icon size={18} aria-hidden className="text-node-muted" />
          <span className="text-caption text-node-muted">{t(emptyLabelKeyFor(node.type))}</span>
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
