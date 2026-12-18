import type { ReactNode } from 'react'
import { cn } from '@/shared/ui/cn'

/** 详情三标签条：本地呈现控件，角色 / 选中态由按钮与 aria 承担。 */
export interface TabItem<T extends string> {
  id: T
  label: ReactNode
}

export interface TabStripProps<T extends string> {
  tabs: readonly TabItem<T>[]
  active: T
  onChange: (id: T) => void
  'aria-label'?: string
}

export function TabStrip<T extends string>({
  tabs,
  active,
  onChange,
  ...rest
}: TabStripProps<T>) {
  return (
    <div
      role="tablist"
      aria-label={rest['aria-label']}
      className="inline-flex items-center gap-1 rounded-md bg-control-track p-0.5"
    >
      {tabs.map((tab) => {
        const selected = tab.id === active
        return (
          <button
            key={tab.id}
            type="button"
            role="tab"
            aria-selected={selected}
            data-selected={selected ? 'true' : undefined}
            onClick={() => onChange(tab.id)}
            className={cn(
              'inline-flex h-8 select-none items-center whitespace-nowrap rounded-md px-3 text-ui text-muted',
              'transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:bg-control-selected-bg hover:text-control-selected-fg active:bg-control-selected-active',
              'data-[selected=true]:bg-control-selected-bg data-[selected=true]:text-control-selected-fg data-[selected=true]:hover:bg-control-selected-hover',
            )}
          >
            {tab.label}
          </button>
        )
      })}
    </div>
  )
}
