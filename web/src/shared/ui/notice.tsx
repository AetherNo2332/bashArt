import type { ReactNode } from 'react'
import { cn } from './cn'

export type NoticeTone = 'info' | 'warning' | 'danger'
export type NoticeRadius = 'md' | 'lg'

const TONES: Record<NoticeTone, string> = {
  info: 'border-info-soft bg-info-soft text-info',
  warning: 'border-warning-soft bg-warning-soft text-warning',
  danger: 'border-danger-soft bg-danger-soft text-danger',
}

const RADII: Record<NoticeRadius, string> = {
  md: 'rounded-md',
  lg: 'rounded-lg',
}

/**
 * 轻量提示条：失败 Callout / 缺口说明 / 脱敏说明共用。
 * 颜色只走语义 soft token，不写色值字面量；圆角档由 `radius` 表达（默认 md）。
 */
export function Notice(props: {
  tone?: NoticeTone
  radius?: NoticeRadius
  children: ReactNode
  className?: string
}) {
  const tone = props.tone ?? 'info'
  const radius = props.radius ?? 'md'
  return (
    <div
      role="status"
      className={cn(
        'border px-3 py-2 text-caption leading-[var(--lh-body)]',
        RADII[radius],
        TONES[tone],
        props.className,
      )}
    >
      {props.children}
    </div>
  )
}
