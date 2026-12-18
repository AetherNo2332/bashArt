import type { ReactNode } from 'react'
import { cn } from '@/shared/ui/cn'

/** 新建页三栏共用的呈现小件：分区卡片 / 字段标签 / 选项卡片。纯展示，不接取数与校验。 */

export function SectionCard(props: { title: string; description?: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-3 rounded-lg border border-line bg-surface p-4 shadow-xs">
      <header className="flex flex-col gap-1">
        <h2 className="text-heading font-medium text-fg">{props.title}</h2>
        {props.description ? (
          <p className="text-caption leading-[var(--lh-body)] text-muted">{props.description}</p>
        ) : null}
      </header>
      {props.children}
    </section>
  )
}

export function FieldLabel({ children }: { children: ReactNode }) {
  return <p className="text-label font-semibold text-muted">{children}</p>
}

export function OptionCard(props: {
  selected: boolean
  disabled: boolean
  label: string
  hint?: string
  onClick: () => void
}) {
  return (
    <button
      type="button"
      aria-pressed={props.selected}
      disabled={props.disabled}
      onClick={props.onClick}
      className={cn(
        'flex flex-col items-start gap-1 rounded-lg border border-line bg-surface px-3 py-2 text-left transition-colors',
        'hover:border-line-strong disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:border-line-subtle disabled:hover:bg-control-surface-disabled disabled:hover:border-line-subtle',
        props.selected && 'border-line-strong bg-accent-soft',
      )}
    >
      <span className="text-label font-semibold text-fg">{props.label}</span>
      {props.hint ? <span className="text-caption text-muted">{props.hint}</span> : null}
    </button>
  )
}
