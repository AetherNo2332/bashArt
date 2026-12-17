import { cn } from '@/shared/ui/cn'

/**
 * 总览统计卡：指标名 + 数值（未接入为 null 占位）+ 辅助说明。
 * 纯呈现，不接取数；外观只走语义 token。
 */
export function StatCard(props: {
  label: string
  value: string | number | null
  hint?: string
  className?: string
}) {
  const { label, value, hint, className } = props
  return (
    <div className={cn('rounded-md border border-line bg-surface p-5', className)}>
      <p className="text-label font-semibold uppercase tracking-[var(--ls-caps)] text-muted">{label}</p>
      <p className="mt-2 text-title font-semibold text-fg">{value === null ? '—' : value}</p>
      {hint ? <p className="mt-2 text-caption text-muted">{hint}</p> : null}
    </div>
  )
}
