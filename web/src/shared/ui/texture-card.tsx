import type { ComponentProps } from 'react'
import { cn } from './cn'

/** Texture Card keeps the surface gradient and a single themed outline. */
export function TextureCard({ className, children, ...props }: ComponentProps<'div'>) {
  return (
    <div
      data-slot="texture-card"
      className={cn('bc-texture-card rounded-2xl border border-line bg-surface p-2', className)}
      {...props}
    >
      {children}
    </div>
  )
}

export function TextureCardHeader({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('px-6 pt-6', className)} {...props} />
}

export function TextureCardTitle({ className, ...props }: ComponentProps<'h3'>) {
  return <h3 className={cn('pl-2 text-title font-semibold leading-tight text-fg', className)} {...props} />
}

export function TextureCardDescription({ className, ...props }: ComponentProps<'p'>) {
  return <p className={cn('pl-2 text-caption text-muted', className)} {...props} />
}

export function TextureCardContent({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('px-6 py-4', className)} {...props} />
}

export function TextureCardFooter({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('flex items-center justify-between gap-2 px-6 py-4', className)} {...props} />
}

export function TextureSeparator({ className }: { className?: string }) {
  return <div className={cn('border-t border-line-subtle', className)} />
}
