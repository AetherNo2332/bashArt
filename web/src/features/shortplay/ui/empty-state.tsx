import type { ReactNode } from 'react'
import { Film } from 'lucide-react'

/** 空态原子：图标 + 标题 + 说明 + 可选动作。 */
export interface EmptyStateProps {
  title: string
  hint?: string
  action?: ReactNode
}

export function EmptyState({ title, hint, action }: EmptyStateProps) {
  return (
    <div className="flex h-full flex-col items-center justify-center gap-2 p-8 text-center">
      <Film className="size-10 text-faint" aria-hidden />
      <div className="flex flex-col gap-1">
        <p className="text-heading font-medium text-fg">{title}</p>
        {hint ? <p className="max-w-sm text-body text-muted">{hint}</p> : null}
      </div>
      {action}
    </div>
  )
}
