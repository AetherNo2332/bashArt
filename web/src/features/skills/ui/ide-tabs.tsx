import { Pin, X } from 'lucide-react'
import { cn } from '@/shared/ui/cn'
import type { IdeTab } from '../hooks/use-ide-session'

export interface IdeTabsProps {
  tabs: IdeTab[]
  activePath: string | null
  onSelect: (path: string) => void
  onClose: (path: string) => void
}

function basename(path: string): string {
  const segments = path.split('/')
  return segments[segments.length - 1] ?? path
}

/** 标签页行：单击切换、中键关闭、固定标记；活动态高亮。 */
export function IdeTabs(props: IdeTabsProps) {
  const { tabs, activePath, onSelect, onClose } = props
  return (
    <div className="flex h-9 items-center gap-1 overflow-x-auto border-b border-line bg-sunken px-2">
      {tabs.map((tab) => {
        const selected = tab.path === activePath
        return (
          <div
            key={tab.path}
            role="tab"
            aria-selected={selected}
            onMouseDown={(event) => {
              if (event.button === 1) {
                event.preventDefault()
                onClose(tab.path)
              }
            }}
            className={cn(
              'group flex h-7 shrink-0 items-center gap-1.5 rounded-md px-2 text-label text-muted',
              'transition-colors duration-[var(--motion-dur-fast)] hover:text-fg',
              selected && 'bg-control-selected-bg text-control-selected-fg',
            )}
          >
            {tab.pinned ? <Pin className="size-3 shrink-0" /> : null}
            <button type="button" className="max-w-32 truncate" onClick={() => onSelect(tab.path)}>
              {basename(tab.path)}
            </button>
            <button
              type="button"
              aria-label="close"
              className="inline-flex items-center rounded-xs text-faint opacity-0 transition-colors hover:bg-line-subtle hover:text-fg group-hover:opacity-100"
              onClick={() => onClose(tab.path)}
            >
              <X className="size-3" />
            </button>
          </div>
        )
      })}
    </div>
  )
}
