import type { ReactNode } from 'react'
import { cn } from '@/shared/ui/cn'

export type NoticeTone = 'info' | 'warning' | 'danger'

const TONES: Record<NoticeTone, string> = {
  info: 'border-info-soft bg-info-soft text-info',
  warning: 'border-warning-soft bg-warning-soft text-warning',
  danger: 'border-danger-soft bg-danger-soft text-danger',
}

/**
 * 轻量提示条：失败 Callout / 缺口说明 / 脱敏说明共用。
 * 颜色只走语义 soft token，不写色值字面量。
 */
export function Notice(props: { tone?: NoticeTone; children: ReactNode; className?: string }) {
  const tone = props.tone ?? 'info'
  return (
    <div
      role="status"
      className={cn(
        'rounded-md border px-3 py-2 text-caption leading-[var(--lh-body)]',
        TONES[tone],
        props.className,
      )}
    >
      {props.children}
    </div>
  )
}
