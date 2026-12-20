import type { SVGProps } from 'react'
import { cn } from './cn'

/** Legacy 24px four-point sparkle used for credit and AI affordances. */
export function CreditStar({ className, ...props }: SVGProps<SVGSVGElement>) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="currentColor"
      aria-hidden="true"
      className={cn('size-4 shrink-0', className)}
      {...props}
    >
      <path d="M12 3.05c.95 5.1 3.85 8 8.95 8.95-5.1.95-8 3.85-8.95 8.95-.95-5.1-3.85-8-8.95-8.95 5.1-.95 8-3.85 8.95-8.95Z" />
    </svg>
  )
}
