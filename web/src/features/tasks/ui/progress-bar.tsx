import { cn } from '@/shared/ui/cn'

export interface ProgressBarProps {
  /** 0–100。 */
  value: number
  /** 无障碍标签；缺省不标注。 */
  label?: string
  className?: string
}

/** 进度条：role=progressbar，取值夹取由 model 层保证。 */
export function ProgressBar({ value, label, className }: ProgressBarProps) {
  return (
    <div
      role="progressbar"
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={value}
      aria-label={label}
      className={cn('h-1.5 overflow-hidden rounded-full bg-control-surface', className)}
    >
      <div
        className="h-full bg-accent transition-[width] duration-[var(--motion-dur-fast)] ease-out-soft"
        style={{ width: `${value}%` }}
      />
    </div>
  )
}
