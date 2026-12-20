import { m, useMotionTemplate, useMotionValue, useReducedMotion, type HTMLMotionProps } from 'motion/react'
import type { PointerEvent as ReactPointerEvent, ReactNode, Ref } from 'react'
import { cn } from './cn'

export type SpotlightSurfaceProps = Omit<HTMLMotionProps<'div'>, 'children'> & {
  children?: ReactNode
  /** 语义 CSS 颜色值，默认取主题 token `--bc-accent-soft`。 */
  spotlightColor?: string
  spotlightRadius?: number
  contentClassName?: string
  ref?: Ref<HTMLDivElement>
}

/**
 * 中性指针追光表面（移植自 legacy Aceternity Card Spotlight）。
 * 使用 `m.*` 兼容 `<LazyMotion strict>`，全走 `--bc-*` 语义 token，自动响应 reduced-motion。
 */
export function SpotlightSurface({
  children,
  className,
  contentClassName,
  spotlightColor = 'var(--bc-accent-soft)',
  spotlightRadius = 220,
  onPointerEnter,
  onPointerLeave,
  onPointerMove,
  ref,
  ...props
}: SpotlightSurfaceProps) {
  const mouseX = useMotionValue(0)
  const mouseY = useMotionValue(0)
  const reducedMotion = useReducedMotion()
  const maskImage = useMotionTemplate`radial-gradient(${spotlightRadius}px circle at ${mouseX}px ${mouseY}px, var(--bc-fg), transparent 78%)`

  const updatePointer = (event: ReactPointerEvent<HTMLDivElement>) => {
    const bounds = event.currentTarget.getBoundingClientRect()
    mouseX.set(event.clientX - bounds.left)
    mouseY.set(event.clientY - bounds.top)
  }

  return (
    <m.div
      ref={ref}
      className={cn('group/spotlight relative isolate', className)}
      onPointerEnter={(event) => {
        updatePointer(event)
        onPointerEnter?.(event)
      }}
      onPointerMove={(event) => {
        updatePointer(event)
        onPointerMove?.(event)
      }}
      onPointerLeave={(event) => onPointerLeave?.(event)}
      {...props}
    >
      <m.span
        aria-hidden
        className="pointer-events-none absolute -inset-px z-0 rounded-[inherit] opacity-0 transition-opacity duration-[var(--motion-dur-fast)] ease-out-soft group-hover/spotlight:opacity-100"
        style={{
          backgroundColor: spotlightColor,
          maskImage,
          WebkitMaskImage: maskImage,
          opacity: reducedMotion ? 0 : undefined,
        }}
      />
      <div className={cn(contentClassName ?? 'relative z-10 flex min-h-0 flex-1 flex-col')}>{children}</div>
    </m.div>
  )
}
