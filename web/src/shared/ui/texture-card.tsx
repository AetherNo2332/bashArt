import type { ComponentProps } from 'react'
import { cn } from './cn'

/** Cult UI Texture Card's four nested hairline frames, mapped to theme tokens. */
export function TextureCard({ className, children, ...props }: ComponentProps<'div'>) {
  return (
    <div
      data-slot="texture-card"
      className={cn('bc-texture-card rounded-[24px] border border-line bg-surface p-px', className)}
      {...props}
    >
      <div className="bc-texture-card-layer rounded-[23px] border border-line-strong p-px">
        <div className="bc-texture-card-layer rounded-[22px] border border-line p-px">
          <div className="bc-texture-card-layer rounded-[21px] border border-line-subtle p-px">
            <div className="bc-texture-card-core w-full rounded-[20px] border border-line-subtle">{children}</div>
          </div>
        </div>
      </div>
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
