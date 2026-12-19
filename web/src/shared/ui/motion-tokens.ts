/**
 * 共享动效参数（对齐 legacy aceternity-motion.ts 与 styles.css --motion-*）。
 * 仅配合 `motion/react` 的 `m.*` + `<LazyMotion features={domAnimation} strict>` 使用。
 */
export const motionTokens = {
  duration: {
    instant: 0.12,
    state: 0.2,
    panel: 0.32,
  },
  spring: {
    dock: { type: 'spring' as const, mass: 0.12, stiffness: 220, damping: 18 },
    surface: { type: 'spring' as const, mass: 0.32, stiffness: 280, damping: 26 },
    panel: { type: 'spring' as const, mass: 0.42, stiffness: 320, damping: 28 },
  },
  easing: {
    enter: [0.2, 0.85, 0.18, 1] as const,
    exit: [0.4, 0, 1, 1] as const,
  },
} as const
