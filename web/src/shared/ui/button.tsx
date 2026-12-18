import type { ButtonHTMLAttributes, ReactNode, Ref } from 'react'
import { cn } from './cn'

/**
 * 按钮：外观对齐老项目 `styles/button-tokens.css` + globals 覆盖层（墨色单色体系）。
 * 所有配色来自 `--bc-*` 语义 token 投影，没有调色板类，也没有色值字面量。
 * 深/浅色由 token 决定，组件里不出现 `dark:` 分支。
 *
 * 尺寸口径：root 档 sm/md/lg = 30/36/42（老 controlHeightSM/controlHeight/controlHeightLG）。
 * 工作台（workbench skin）34/28/40 由调用方 className 覆盖，不在共享层写死。
 */
export type ButtonVariant = 'default' | 'outline' | 'ghost' | 'subtle' | 'danger'
export type ButtonSize = 'sm' | 'md' | 'lg' | 'icon' | 'icon-sm'

const VARIANTS: Record<ButtonVariant, string> = {
  // 主实心：实底 → hover → active；fg 固定反色；禁用落中性禁用底 + 可读 muted 字（不再整体 .42 压暗）。
  default:
    'bg-accent text-accent-fg hover:bg-accent-hover active:bg-accent-active shadow-xs disabled:bg-control-surface-disabled disabled:text-muted disabled:hover:bg-control-surface-disabled disabled:active:bg-control-surface-disabled',
  // 次/描边：实体键，1px 边缘；hover/active 走浅灰阶
  outline:
    'bg-surface text-fg border border-line hover:border-line-strong hover:bg-line-subtle active:bg-control-surface-hover shadow-xs disabled:bg-surface disabled:text-muted disabled:border-line-subtle disabled:hover:bg-surface disabled:hover:border-line-subtle disabled:active:bg-surface',
  // 幽灵：透明底，只在 hover/active 出现底色；默认字色低于主字色
  ghost:
    'bg-transparent text-muted border border-transparent hover:bg-line-subtle hover:text-fg active:bg-control-surface-hover disabled:bg-transparent disabled:text-muted disabled:hover:bg-transparent disabled:hover:text-muted disabled:active:bg-transparent',
  // 浅底（tonal）：放在已有表面里的触发器，不画边，只用一层浅底
  subtle:
    'bg-control-surface text-fg border border-transparent hover:bg-control-surface-hover active:bg-control-surface-active disabled:bg-control-surface-disabled disabled:text-muted disabled:hover:bg-control-surface-disabled disabled:active:bg-control-surface-disabled',
  // 危险：独立红阶，hover/active 各自收深，不用 opacity 近似；禁用同样落中性禁用底
  danger:
    'bg-danger text-inverse border border-transparent hover:bg-danger-hover active:bg-danger-active shadow-xs disabled:bg-control-surface-disabled disabled:text-muted disabled:hover:bg-control-surface-disabled disabled:active:bg-control-surface-disabled',
}

const SIZES: Record<ButtonSize, string> = {
  sm: 'h-[30px] gap-1.5 rounded-md px-2 text-caption',
  md: 'h-9 gap-1.5 rounded-md px-3 text-ui',
  lg: 'h-[42px] gap-1.5 rounded-md px-4 text-body',
  icon: 'h-9 w-9 rounded-md justify-center',
  'icon-sm': 'h-[30px] w-[30px] rounded-md justify-center',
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
        'inline-flex shrink-0 select-none items-center font-medium transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
        // 老项目 icon 口径：16px / stroke 1.75；调用方自带的尺寸类可覆盖
        '[&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:stroke-[1.75]',
        // disabled：不再整钮 opacity 压暗（灰底灰字看不清）；禁用配色由各 variant 的显式 token 组合负责，
        // 这里只统一去阴影与光标（对齐老项目 control-disabled-bg/fg 的 opacity:1 口径）。
        'disabled:cursor-not-allowed disabled:shadow-none',
        VARIANTS[variant],
        SIZES[size],
        className,
      )}
      {...rest}
    />
  )
}
