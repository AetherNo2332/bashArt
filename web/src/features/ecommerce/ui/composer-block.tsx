import type { ReactNode } from 'react'

/**
 * 创作面板分区壳：标题 + 可选 hint + 右侧操作槽位，细分隔线，不套卡片。
 * 只做外观骨架，不含业务规则。
 */
export function ComposerBlock(props: {
  title: string
  hint?: string
  action?: ReactNode
  children: ReactNode
}) {
  const { title, hint, action, children } = props
  return (
    <section className="flex flex-col gap-3 border-t border-line-subtle pt-3">
      <div className="flex items-start justify-between gap-2">
        <div className="flex flex-col gap-0.5">
          <h3 className="text-heading font-semibold text-fg">{title}</h3>
          {hint ? <p className="text-caption text-muted">{hint}</p> : null}
        </div>
        {action}
      </div>
      {children}
    </section>
  )
}
