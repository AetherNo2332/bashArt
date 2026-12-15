import type { ButtonHTMLAttributes, ReactNode, Ref } from 'react'
import { cn } from './cn'

/**
 * 按钮：所有配色来自 `--bc-*` 语义变量，没有调色板类，也没有色值字面量。
 * 深/浅色由 token 决定，组件里不出现 `dark:` 分支。
 */
export type ButtonVariant = 'default' | 'outline' | 'ghost' | 'subtle' | 'danger'
export type ButtonSize = 'sm' | 'md' | 'lg' | 'icon' | 'icon-sm'

const VARIANTS: Record<ButtonVariant, string> = {
  default: 'bg-accent text-accent-fg border border-transparent hover:bg-accent-hover',
  outline: 'bg-transparent text-fg border border-line hover:border-line-strong hover:bg-sunken',
  ghost: 'bg-transparent text-muted border border-transparent hover:bg-line-subtle hover:text-fg',
  subtle: 'bg-sunken text-fg border border-transparent hover:bg-line-subtle',
  danger: 'bg-danger text-inverse border border-transparent hover:opacity-90',
}

const SIZES: Record<ButtonSize, string> = {
  sm: 'h-7 gap-1 rounded-md px-2 text-label',
  md: 'h-8 gap-1.5 rounded-md px-3 text-ui',
  lg: 'h-9 gap-2 rounded-lg px-4 text-body',
  icon: 'h-8 w-8 rounded-md justify-center',
  'icon-sm': 'h-7 w-7 rounded-md justify-center',
}

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant
  size?: ButtonSize
  /** React 19 把 ref 当普通 prop 传：Radix `asChild` 需要一个能接住 ref 的 DOM 节点。 */
  ref?: Ref<HTMLButtonElement>
  children?: ReactNode
}

export function Button({
  variant = 'outline',
  size = 'md',
  className,
  type = 'button',
  ...rest
}: ButtonProps) {
  return (
    <button
      type={type}
      className={cn(
        'inline-flex select-none items-center font-medium transition-colors duration-[var(--motion-dur-fast)] ease-out-soft disabled:cursor-not-allowed disabled:opacity-50',
        VARIANTS[variant],
        SIZES[size],
        className,
      )}
      {...rest}
    />
  )
}