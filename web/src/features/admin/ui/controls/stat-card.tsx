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
    <div className={cn('rounded-lg border border-line bg-surface px-4 py-3 shadow-xs', className)}>
      <p className="text-caption text-muted">{label}</p>
      <p className="mt-1 text-title font-medium text-fg">{value === null ? '—' : value}</p>
      {hint ? <p className="mt-1 text-caption text-faint">{hint}</p> : null}
    </div>
  )
}
