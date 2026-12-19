import { Moon, Sun } from 'lucide-react'
import { useRef, type ButtonHTMLAttributes } from 'react'
import { cn } from './cn'

export type ThemeTogglerVariant = 'circle' | 'square' | 'triangle' | 'diamond' | 'hexagon' | 'rectangle' | 'star'

export interface ThemeTogglerRequest {
  origin: { x: number; y: number }
  variant?: ThemeTogglerVariant
  duration?: number
  fromCenter?: boolean
}

export interface AnimatedThemeTogglerProps extends Omit<
  ButtonHTMLAttributes<HTMLButtonElement>,
  'children' | 'onClick' | 'onToggle' | 'type'
> {
  theme: 'light' | 'dark'
  label: string
  onToggle: (request: ThemeTogglerRequest) => void
  variant?: ThemeTogglerVariant
  duration?: number
  fromCenter?: boolean
}

/**
 * Legacy AnimatedThemeToggler's visual trigger. The actual clip-path reveal
 * and View Transition orchestration stay in app/providers/theme-runtime.
 */
export function AnimatedThemeToggler({
  theme,
  label,
  onToggle,
  variant = 'circle',
  duration = 400,
  fromCenter = false,
  className,
  ...rest
}: AnimatedThemeTogglerProps) {
  const buttonRef = useRef<HTMLButtonElement>(null)

  const handleClick = () => {
    const button = buttonRef.current
    if (!button) return
    const bounds = button.getBoundingClientRect()
    onToggle({
      origin: {
        x: bounds.left + bounds.width / 2,
        y: bounds.top + bounds.height / 2,
      },
      variant,
      duration,
      fromCenter,
    })
  }

  return (
    <button
      ref={buttonRef}
      type="button"
      aria-label={label}
      title={label}
      onClick={handleClick}
      className={cn(
        'bc-theme-toggle inline-flex shrink-0 items-center justify-center rounded-md text-muted transition-colors duration-150 ease-out-soft hover:bg-menu-item-hover hover:text-fg active:bg-control-surface-active',
        className,
      )}
      {...rest}
    >
      {theme === 'dark' ? <Sun aria-hidden className="size-4" /> : <Moon aria-hidden className="size-4" />}
      <span className="sr-only">{label}</span>
    </button>
  )
}
