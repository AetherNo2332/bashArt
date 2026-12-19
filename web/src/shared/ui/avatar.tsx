import { Avatar as AvatarPrimitive } from 'radix-ui'
import type { ComponentProps, ComponentPropsWithoutRef } from 'react'
import { cn } from './cn'

const AVATAR_SIZE = {
  sm: 'size-6',
  default: 'size-8',
  lg: 'size-10',
} as const

export function Avatar({
  className,
  size = 'default',
  ...props
}: ComponentProps<typeof AvatarPrimitive.Root> & {
  size?: keyof typeof AVATAR_SIZE
}) {
  return (
    <AvatarPrimitive.Root
      data-slot="avatar"
      data-size={size}
      className={cn(
        'group/avatar relative flex shrink-0 select-none overflow-hidden rounded-full border border-line bg-sunken',
        AVATAR_SIZE[size],
        className,
      )}
      {...props}
    />
  )
}

export function AvatarImage({ className, ...props }: ComponentProps<typeof AvatarPrimitive.Image>) {
  return (
    <AvatarPrimitive.Image
      data-slot="avatar-image"
      className={cn('aspect-square size-full rounded-full object-cover', className)}
      {...props}
    />
  )
}

export function AvatarFallback({ className, ...props }: ComponentProps<typeof AvatarPrimitive.Fallback>) {
  return (
    <AvatarPrimitive.Fallback
      data-slot="avatar-fallback"
      className={cn(
        'flex size-full items-center justify-center rounded-full bg-sunken text-label font-medium text-muted',
        className,
      )}
      {...props}
    />
  )
}

export function AvatarBadge({ className, ...props }: ComponentPropsWithoutRef<'span'>) {
  return (
    <span
      data-slot="avatar-badge"
      className={cn(
        'absolute right-0 bottom-0 z-10 inline-flex size-2.5 items-center justify-center rounded-full bg-accent text-accent-fg ring-2 ring-app select-none',
        className,
      )}
      {...props}
    />
  )
}

export function AvatarGroup({ className, ...props }: ComponentPropsWithoutRef<'div'>) {
  return <div data-slot="avatar-group" className={cn('group/avatar-group flex -space-x-2', className)} {...props} />
}

export function AvatarGroupCount({ className, ...props }: ComponentPropsWithoutRef<'div'>) {
  return (
    <div
      data-slot="avatar-group-count"
      className={cn(
        'relative flex size-8 shrink-0 items-center justify-center rounded-full bg-sunken text-label font-medium text-muted ring-2 ring-app',
        className,
      )}
      {...props}
    />
  )
}
