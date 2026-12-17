import type { ReactNode } from 'react'
import { cn } from '@/shared/ui/cn'

/**
 * 设置分组卡片：标题 + 描述 + 操作位 + 内容槽位。
 * 纯呈现容器，不接取数 / 校验；外观只走语义 token。
 */
export function SettingsCard(props: {
  title: string
  description?: string
  actions?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <section
      className={cn(
        'rounded-lg border border-line bg-surface shadow-xs',
        props.className,
      )}
    >
      <header className="flex items-start justify-between gap-3 border-b border-line-subtle px-4 py-3">
        <div className="min-w-0">
          <h2 className="text-heading font-medium text-fg">{props.title}</h2>
          {props.description ? (
            <p className="mt-1 text-caption leading-[var(--lh-body)] text-muted">
              {props.description}
            </p>
          ) : null}
        </div>
        {props.actions ? <div className="flex shrink-0 items-center gap-2">{props.actions}</div> : null}
      </header>
      <div className="flex flex-col gap-4 px-4 py-4">{props.children}</div>
    </section>
  )
}
