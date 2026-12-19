import type { CSSProperties } from 'react'
import { cn } from './cn'

export interface FluidOrbProps {
  size?: number
  color?: string
  className?: string
}

/** Legacy fluid orb visual, using the CSS fallback material and no device polling. */
export function FluidOrb({ size = 60, color, className }: FluidOrbProps) {
  const style: CSSProperties = { width: size, height: size }
  if (color) {
    ;(style as CSSProperties & Record<'--fluid-orb-color', string>)['--fluid-orb-color'] = color
  }
  return (
    <span aria-hidden="true" className={cn('fluid-orb', className)} style={style}>
      <span className="fluid-orb-fallback" />
    </span>
  )
}
