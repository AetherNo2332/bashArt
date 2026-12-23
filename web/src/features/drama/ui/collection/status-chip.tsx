import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { projectStatusKey } from '../../model/labels'
import type { DramaProjectStatus } from '../../model/types'

const BADGE_CLASS: Record<DramaProjectStatus, string> = {
  running: 'bg-accent-soft text-fg',
  paused: 'bg-warning-soft text-warning',
  completed: 'bg-success-soft text-success',
  draft: 'bg-glass text-muted backdrop-blur-[10px]',
}

const DOT_CLASS: Record<DramaProjectStatus, string> = {
  running: 'bg-fg',
  paused: 'bg-warning',
  completed: 'bg-success',
  draft: 'bg-faint',
}

export function statusDotClass(status: DramaProjectStatus): string {
  return DOT_CLASS[status]
}

/** 作品状态 chip：对齐 legacy 22px 胶囊、11px 字重与呼吸圆点语义色。 */
export function StatusChip({
  status,
  size = 'card',
  className,
}: {
  status: DramaProjectStatus
  size?: 'card' | 'bar'
  className?: string
}) {
  const t = useT()
  return (
    <span
      className={cn(
        'inline-flex shrink-0 items-center gap-2 rounded-full px-2 text-label font-medium',
        size === 'bar' ? 'h-6' : 'h-[22px]',
        BADGE_CLASS[status],
        className,
      )}
    >
      <span
        aria-hidden
        className={cn(
          'size-[7px] shrink-0 rounded-full',
          DOT_CLASS[status],
          status === 'running' && 'animate-drama-dot',
        )}
      />
      {t(projectStatusKey(status))}
    </span>
  )
}
