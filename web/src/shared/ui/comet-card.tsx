import {
  m,
  useMotionTemplate,
  useMotionValue,
  useReducedMotion,
  useSpring,
  useTransform,
  type HTMLMotionProps,
  type MotionStyle,
} from 'motion/react'
import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { cn } from './cn'
import { motionTokens } from './motion-tokens'

export type CometCardProps = Omit<HTMLMotionProps<'div'>, 'children'> & {
  children?: ReactNode
  containerClassName?: string
  rotateDepth?: number
  translateDepth?: number
  disabled?: boolean
  glare?: boolean
}

/**
 * 3D 指针倾斜高光卡片（移植自 legacy Aceternity Comet Card）。
 * 使用 `m.*` 兼容 `<LazyMotion strict>`，全走 `--bc-*` token；
 * 不在 UI 内挂全局 `window` 事件（G16），在 pointer leave / cancel / blur 时复位。
 */
export function CometCard({
  containerClassName,
  className,
  rotateDepth = 5.5,
  translateDepth = 5,
  disabled = false,
  glare = true,
  children,
  style,
  onMouseEnter,
  onMouseMove,
  onMouseLeave,
  onPointerCancel,
  onBlur,
  ...props
}: CometCardProps) {
  const reducedMotion = useReducedMotion()
  const motionEnabled = !disabled && !reducedMotion
  const [motionActive, setMotionActive] = useState(false)
  const x = useMotionValue(0)
  const y = useMotionValue(0)
  const springX = useSpring(x, motionTokens.spring.surface)
  const springY = useSpring(y, motionTokens.spring.surface)
  const rotateX = useTransform(springY, [-0.5, 0.5], [-rotateDepth, rotateDepth])
  const rotateY = useTransform(springX, [-0.5, 0.5], [rotateDepth, -rotateDepth])
  const translateX = useTransform(springX, [-0.5, 0.5], [-translateDepth, translateDepth])
  const translateY = useTransform(springY, [-0.5, 0.5], [translateDepth, -translateDepth])
  const glareX = useTransform(springX, [-0.5, 0.5], [12, 88])
  const glareY = useTransform(springY, [-0.5, 0.5], [8, 92])
  const glareBackground = useMotionTemplate`radial-gradient(circle at ${glareX}% ${glareY}%, color-mix(in srgb, var(--bc-fg) 42%, transparent) 0%, color-mix(in srgb, var(--bc-fg) 14%, transparent) 24%, transparent 66%)`

  const motionStyle: MotionStyle =
    motionEnabled && motionActive
      ? { ...(style as MotionStyle), rotateX, rotateY, x: translateX, y: translateY }
      : { ...(style as MotionStyle) }

  const resetMotion = useCallback(() => {
    x.set(0)
    y.set(0)
    setMotionActive(false)
  }, [x, y])

  useEffect(() => {
    if (!motionEnabled) resetMotion()
  }, [motionEnabled, resetMotion])

  return (
    <div
      className={cn('bc-comet-perspective h-full w-full', containerClassName)}
      data-comet-active={motionEnabled && motionActive ? 'true' : 'false'}
    >
      <m.div
        {...props}
        className={cn('bc-comet-card relative h-full w-full', className)}
        data-comet-active={motionEnabled && motionActive ? 'true' : 'false'}
        style={motionStyle}
        whileHover={motionEnabled && motionActive ? { scale: 1.022 } : undefined}
        transition={motionTokens.spring.surface}
        onMouseEnter={(event) => {
          if (motionEnabled) setMotionActive(true)
          onMouseEnter?.(event)
        }}
        onMouseMove={(event) => {
          if (motionEnabled) {
            const rect = event.currentTarget.getBoundingClientRect()
            x.set((event.clientX - rect.left) / Math.max(rect.width, 1) - 0.5)
            y.set((event.clientY - rect.top) / Math.max(rect.height, 1) - 0.5)
          }
          onMouseMove?.(event)
        }}
        onMouseLeave={(event) => {
          resetMotion()
          onMouseLeave?.(event)
        }}
        onPointerCancel={(event) => {
          resetMotion()
          onPointerCancel?.(event)
        }}
        onBlur={(event) => {
          resetMotion()
          onBlur?.(event)
        }}
      >
        <div className="relative z-10 h-full w-full rounded-[inherit]">{children}</div>
        {glare && motionEnabled && motionActive ? (
          <m.div
            aria-hidden
            className="pointer-events-none absolute inset-0 z-20 rounded-[inherit] mix-blend-soft-light"
            style={{ background: glareBackground, opacity: 0.72 }}
          />
        ) : null}
      </m.div>
    </div>
  )
}
