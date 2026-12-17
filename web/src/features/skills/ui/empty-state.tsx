import type { ReactNode } from 'react'
import { cn } from '@/shared/ui/cn'

export interface EmptyStateProps {
  title: string
  description?: string
  action?: ReactNode
  className?: string
}

/** 空态 / 不可用占位块：标题 + 说明 + 可选动作槽，全部走语义 token。 */
export function EmptyState(props: EmptyStateProps) {
  return (
    <div
      className={cn(
        'flex h-full flex-col items-center gap-2 p-8 text-center',
        props.className,
      )}
    >
      <p className="text-heading font-medium text-fg">{props.title}</p>
      {props.description ? (
        <p className="max-w-md text-body leading-[var(--lh-body)] text-muted">{props.description}</p>
      ) : null}
      {props.action ? <div className="mt-2 flex items-center gap-2">{props.action}</div> : null}
    </div>
  )
}
