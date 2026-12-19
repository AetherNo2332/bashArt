import { m, AnimatePresence } from 'motion/react'
import { useState, type CSSProperties, type MouseEvent, type ReactNode } from 'react'
import { cn } from './cn'
import { motionTokens } from './motion-tokens'

export type FloatingDockCommand = {
  kind?: 'command'
  id: string
  label: string
  displayLabel?: string
  icon: ReactNode
  onClick?: (event: MouseEvent<HTMLButtonElement>) => void
  active?: boolean
  disabled?: boolean
  danger?: boolean
  expands?: boolean
}

export type FloatingDockSeparator = {
  kind: 'separator'
  id: string
}

export type FloatingDockEntry = FloatingDockCommand | FloatingDockSeparator

export interface FloatingDockProps {
  items: FloatingDockEntry[]
  size?: 'default' | 'compact'
  embedded?: boolean
  className?: string
  style?: CSSProperties
  ariaLabel: string
  showLabels?: boolean
}

/**
 * 固定格浮动工具坞（移植自 legacy Aceternity Floating Dock）。
 * 使用固定槽位 + `m.*` 按压/活动指示与语义 token，避免 macOS 放大导致的抖动；
 * 不在 UI 内挂全局 window resize 监听（G16），窄屏由 CSS `overflow-x-auto` 兜底。
 */
export function FloatingDock({
  items,
  size = 'default',
  embedded = false,
  className,
  style,
  ariaLabel,
  showLabels = false,
}: FloatingDockProps) {
  const [hoveredId, setHoveredId] = useState<string | null>(null)
  const compact = size === 'compact'

  return (
    <div
      role="toolbar"
      aria-label={ariaLabel}
      data-dock-size={size}
      style={style}
      className={cn(
        'flex max-w-full items-center overflow-x-auto',
        embedded ? 'gap-0.5 px-0.5 shadow-none' : 'gap-0.5 border border-line bg-raised/92 shadow-md backdrop-blur-2xl',
        !embedded && (compact ? 'rounded-xl p-1' : 'rounded-2xl p-2'),
        className,
      )}
    >
      {items.map((entry) => {
        if (entry.kind === 'separator') {
          return <span key={entry.id} aria-hidden className="mx-1 h-5 w-px shrink-0 bg-line" />
        }
        const active = Boolean(entry.active)
        const hovered = hoveredId === entry.id && !entry.disabled
        return (
          <div key={entry.id} className="relative flex shrink-0 items-center">
            <m.button
              type="button"
              disabled={entry.disabled}
              aria-label={entry.label}
              aria-pressed={entry.expands ? undefined : active}
              aria-expanded={entry.expands ? active : undefined}
              title={entry.label}
              whileTap={entry.disabled ? undefined : { scale: 0.94 }}
              transition={motionTokens.spring.dock}
              onMouseEnter={() => setHoveredId(entry.id)}
              onMouseLeave={() => setHoveredId((current) => (current === entry.id ? null : current))}
              onClick={entry.onClick}
              className={cn(
                'relative inline-flex items-center justify-center gap-1.5 rounded-lg border border-transparent text-caption font-medium transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
                compact ? 'h-7 min-w-7 px-1.5' : 'h-8 min-w-8 px-2',
                active ? 'bg-control-selected-bg text-control-selected-fg' : 'text-muted hover:bg-surface-hover hover:text-fg',
                entry.danger && !active && 'text-danger hover:bg-danger-soft hover:text-danger',
                'disabled:cursor-not-allowed disabled:text-muted',
              )}
            >
              <span className="relative z-10 inline-flex shrink-0 items-center justify-center [&>svg]:size-4">
                {entry.icon}
              </span>
              {showLabels ? (
                <span className="relative z-10 whitespace-nowrap">{entry.displayLabel ?? entry.label}</span>
              ) : null}
            </m.button>
            <AnimatePresence>
              {!showLabels && hovered ? (
                <m.span
                  aria-hidden
                  initial={{ opacity: 0, y: 4 }}
                  animate={{ opacity: 1, y: 0 }}
                  exit={{ opacity: 0, y: 2 }}
                  transition={{ duration: motionTokens.duration.instant, ease: motionTokens.easing.enter }}
                  className="pointer-events-none absolute bottom-full left-1/2 z-modal mb-2 -translate-x-1/2 whitespace-nowrap rounded-md border border-line bg-raised px-2 py-1 text-label text-fg shadow-md"
                >
                  {entry.displayLabel ?? entry.label}
                </m.span>
              ) : null}
            </AnimatePresence>
          </div>
        )
      })}
    </div>
  )
}
