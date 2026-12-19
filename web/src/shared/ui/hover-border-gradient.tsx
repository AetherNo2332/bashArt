import { m, useReducedMotion } from 'motion/react'
import { useState, type ComponentPropsWithoutRef, type ElementType, type MouseEvent, type ReactNode } from 'react'
import { cn } from './cn'
import { motionTokens } from './motion-tokens'

export type HoverBorderGradientProps<T extends ElementType = 'div'> = {
  as?: T
  containerClassName?: string
  className?: string
  duration?: number
  children?: ReactNode
} & Omit<ComponentPropsWithoutRef<T>, 'as' | 'children'>

const REST_BORDER =
  'radial-gradient(24% 52% at 50% 0%, color-mix(in srgb, var(--bc-fg) 26%, transparent) 0%, transparent 100%)'
const HOVER_BORDER =
  'radial-gradient(75% 180% at 50% 50%, color-mix(in srgb, var(--bc-fg) 30%, transparent) 0%, transparent 100%)'

/**
 * 中性墨色悬停描边（移植自 legacy Aceternity Hover Border Gradient）。
 * 去除 legacy 的 `setInterval` 轮转以满足 G37 禁轮询，改用悬停/聚焦平滑过渡。
 */
export function HoverBorderGradient<T extends ElementType = 'div'>({
  children,
  containerClassName,
  className,
  as,
  duration = motionTokens.duration.panel,
  onMouseEnter,
  onMouseLeave,
  ...props
}: HoverBorderGradientProps<T>) {
  const Tag = (as ?? 'div') as ElementType
  const reducedMotion = useReducedMotion()
  const [hovered, setHovered] = useState(false)

  return (
    <Tag
      {...props}
      className={cn(
        'relative flex h-min w-full content-center items-center overflow-hidden rounded-2xl bg-surface p-px transition-colors duration-[var(--motion-dur-base)] ease-out-soft',
        containerClassName,
      )}
      onMouseEnter={(event: MouseEvent<HTMLElement>) => {
        setHovered(true)
        ;(onMouseEnter as ((e: MouseEvent<HTMLElement>) => void) | undefined)?.(event)
      }}
      onMouseLeave={(event: MouseEvent<HTMLElement>) => {
        setHovered(false)
        ;(onMouseLeave as ((e: MouseEvent<HTMLElement>) => void) | undefined)?.(event)
      }}
    >
      <div className={cn('relative z-10 w-full rounded-[inherit]', className)}>{children}</div>
      {reducedMotion ? null : (
        <m.div
          aria-hidden
          className="pointer-events-none absolute inset-0 z-0 overflow-hidden rounded-[inherit]"
          style={{ filter: 'blur(1px)' }}
          initial={{ background: REST_BORDER }}
          animate={{ background: hovered ? HOVER_BORDER : REST_BORDER }}
          transition={{ duration, ease: motionTokens.easing.enter }}
        />
      )}
      <div aria-hidden className="pointer-events-none absolute inset-px z-[1] rounded-[inherit] bg-surface" />
    </Tag>
  )
}
