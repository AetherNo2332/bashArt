import type { ReactNode } from 'react'
import { cn } from './cn'

export type EmptyStateVariant = 'muted' | 'prominent'

const VARIANTS: Record<
  EmptyStateVariant,
  { root: string; title: string; description: string }
> = {
  muted: {
    root: 'border-dashed border-line-subtle px-4 py-8',
    title: 'text-ui text-muted',
    description: 'text-caption text-muted',
  },
  prominent: {
    root: 'border-line px-4 py-10',
    title: 'text-heading font-medium text-fg',
    description: 'text-body text-muted',
  },
}

/**
 * 空态：列表 / 模板 / 记录无数据时的统一占位外观。
 * `variant` 表达两档视觉：`muted` 虚线弱提示（默认），`prominent` 实线标题档。
 */
export function EmptyState(props: {
  title: string
  description?: string
  variant?: EmptyStateVariant
  className?: string
}) {
  const variant = props.variant ?? 'muted'
  const v = VARIANTS[variant]
  return (
    <div
      className={cn(
        'flex flex-col items-center gap-2 rounded-lg border bg-sunken text-center',
        v.root,
        props.className,
      )}
    >
      <p className={v.title}>{props.title}</p>
      {props.description ? (
        <p className={cn('max-w-md leading-[var(--lh-body)]', v.description)}>
          {props.description}
        </p>
      ) : null}
    </div>
  )
}
