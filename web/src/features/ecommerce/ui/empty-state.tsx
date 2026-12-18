import type { ReactNode } from 'react'

/** 通用空态 / 缺口外壳：图标槽位 + 标题 + 可选正文。 */
export function EmptyState(props: { title: string; body?: string; icon?: ReactNode }) {
  const { title, body, icon } = props
  return (
    <div className="flex flex-col items-center gap-2 rounded-2xl border border-line-subtle bg-surface px-4 py-8 text-center">
      {icon ? <div className="text-faint">{icon}</div> : null}
      <p className="text-body font-semibold text-fg">{title}</p>
      {body ? <p className="max-w-md text-caption text-muted">{body}</p> : null}
    </div>
  )
}
