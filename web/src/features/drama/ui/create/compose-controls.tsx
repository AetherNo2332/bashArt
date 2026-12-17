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
  return <p className="text-caption font-medium text-muted">{children}</p>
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
        'flex flex-col items-start gap-1 rounded-md border border-line-subtle bg-control-surface px-3 py-2 text-left transition-colors',
        'hover:bg-control-surface-hover disabled:cursor-not-allowed disabled:opacity-[0.42]',
        props.selected && 'border-line-strong bg-control-selected-bg',
      )}
    >
      <span className="text-ui text-fg">{props.label}</span>
      {props.hint ? <span className="text-caption text-faint">{props.hint}</span> : null}
    </button>
  )
}
