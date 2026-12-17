import type { JSX } from 'react'
import type { LucideIcon } from 'lucide-react'

/** 素材库空态原子：图标 + 标题 + 说明，不画外壳边框。 */
export interface AssetEmptyStateProps {
  icon: LucideIcon
  title: string
  body?: string
  hint?: string
}

export function AssetEmptyState(props: AssetEmptyStateProps): JSX.Element {
  const { icon: Icon, title, body, hint } = props
  return (
    <div className="flex h-full flex-col items-center justify-center gap-2 p-8 text-center">
      <Icon className="size-10 text-faint" aria-hidden />
      <p className="text-heading font-medium text-fg">{title}</p>
      {body ? <p className="max-w-sm text-body text-muted">{body}</p> : null}
      {hint ? <p className="text-caption text-faint">{hint}</p> : null}
    </div>
  )
}
