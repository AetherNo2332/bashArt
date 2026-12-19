import { cn } from './cn'

export interface ThinkingLoaderProps {
  /** Labels are driven by the caller's stream state; this component never starts a timer. */
  phases?: string[]
  interval?: number
  phase?: number
  loop?: boolean
  done?: boolean
  doneLabel?: string
  size?: 'sm' | 'md'
  variant?: 'pill' | 'plain'
  className?: string
}

const DEFAULT_PHASES = ['Thinking', 'Searching', 'Reading', 'Writing']
const RAYS = Array.from({ length: 8 }, (_, index) => index)

/** Legacy clean thinking chip with a caller-controlled phase and CSS-only animation. */
export function ThinkingLoader({
  phases = DEFAULT_PHASES,
  phase = 0,
  done = false,
  doneLabel = 'Done',
  size = 'md',
  variant = 'pill',
  className,
}: ThinkingLoaderProps) {
  const labels = phases.length > 0 ? phases : DEFAULT_PHASES.slice(0, 1)
  const index = Math.min(Math.max(Math.floor(Number.isFinite(phase) ? phase : 0), 0), labels.length - 1)
  const label = done ? doneLabel : String(labels[index] ?? '')
  return (
    <span
      className={cn('ui-tlc', variant === 'plain' && 'ui-tlc--plain', className)}
      data-size={size}
      data-done={done ? 'true' : undefined}
      role="status"
      aria-label={label}
    >
      <span className="ui-tlc__spinner" aria-hidden="true">
        {done ? (
          <svg className="ui-tlc__check" viewBox="0 0 16 16">
            <path d="M3.5 8.4 6.6 11.3 12.5 4.9" />
          </svg>
        ) : (
          <svg viewBox="0 0 16 16">
            {RAYS.map((ray) => (
              <line key={ray} x1="8" y1="1.6" x2="8" y2="4" style={{ animationDelay: `${(ray - 8) * 100}ms` }} />
            ))}
          </svg>
        )}
      </span>
      <span className="ui-tlc__text">
        <span className="ui-tlc__label ui-tlc__label--in">{label}</span>
      </span>
    </span>
  )
}
