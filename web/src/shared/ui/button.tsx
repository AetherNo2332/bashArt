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
  // 主实心：实底 → hover → active；fg 固定反色；质感阴影取老 button-tokens.css。
  // 禁用保留墨色实底 + 反色字，只整体降透明度并去阴影（老 primary-buttons.css:25-31）。
  default:
    'bg-accent text-accent-fg hover:bg-accent-hover active:bg-accent-active shadow-button-primary active:shadow-button-primary-active disabled:bg-accent disabled:text-accent-fg disabled:opacity-[var(--bc-button-disabled-opacity)] disabled:shadow-none disabled:hover:bg-accent disabled:active:bg-accent',
  // 次/描边：实体键，1px 边缘；hover/active/fg 对齐老 button-tokens.css 次要按钮一组；
  // 禁用保留实体键底色/边缘/字色，只降透明度（老 unified-buttons.css:57-64）。
  outline:
    'bg-button-secondary text-button-secondary-fg border border-button-secondary-border hover:border-button-secondary-border-hover hover:bg-button-secondary-hover active:bg-button-secondary-active shadow-button-secondary active:shadow-none disabled:bg-button-secondary disabled:text-button-secondary-fg disabled:border-button-secondary-border disabled:opacity-[var(--bc-button-disabled-opacity)] disabled:shadow-none disabled:hover:bg-button-secondary disabled:hover:border-button-secondary-border disabled:active:bg-button-secondary',
  // 幽灵：透明底，只在 hover/active 出现底色；禁用保留原字色并整体降透明度（老 unified-buttons.css:66-69）。
  ghost:
    'bg-transparent text-button-ghost-fg border border-transparent hover:bg-button-ghost-hover-bg hover:text-button-ghost-hover-fg active:bg-button-ghost-active-bg active:text-button-ghost-hover-fg disabled:bg-transparent disabled:text-button-ghost-fg disabled:opacity-[var(--bc-button-disabled-opacity)] disabled:hover:bg-transparent disabled:hover:text-button-ghost-fg disabled:active:bg-transparent',
  // 浅底（tonal）：放在已有表面里的触发器，不画边，只用一层浅底
  subtle:
    'bg-button-tonal text-fg border border-transparent hover:bg-button-tonal-hover-bg active:bg-control-surface-active disabled:bg-button-tonal disabled:text-fg disabled:opacity-[var(--bc-button-disabled-opacity)] disabled:hover:bg-button-tonal disabled:active:bg-button-tonal',
  // 危险：独立红阶（老 button-tokens.css / primary-buttons.css 实心危险档）；禁用保留红底白字降透明度
  danger:
    'bg-danger-solid text-danger-solid-fg border border-transparent hover:bg-danger-solid-hover active:bg-danger-solid-active shadow-button-danger active:shadow-none disabled:bg-danger-solid disabled:text-danger-solid-fg disabled:opacity-[var(--bc-button-disabled-opacity)] disabled:shadow-none disabled:hover:bg-danger-solid disabled:active:bg-danger-solid',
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
        // 老项目 icon 口径：16px / stroke 1.75；图标侧光学内边距 -2px（老 unified-buttons.css:89-91）。
        '[&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:stroke-[1.75] [&>svg:first-child:not(:only-child)]:-ml-0.5',
        // 持久选择态（老 globals.css `.ant-btn[aria-pressed="true"]`）：软选中底 + selected 前景，
        // 不把反相主按钮色复用到普通选中态；hover/active 走 selected-hover/active。
        'aria-pressed:border-transparent aria-pressed:bg-control-selected-bg aria-pressed:text-control-selected-fg aria-pressed:shadow-none',
        'aria-pressed:hover:bg-control-selected-hover aria-pressed:hover:text-control-selected-fg aria-pressed:active:bg-control-selected-active aria-pressed:active:text-control-selected-fg',
        'aria-pressed:disabled:bg-control-surface-disabled aria-pressed:disabled:text-muted',
        // disabled：老项目口径是保留原按钮层级（主按钮墨底、次要实体键、幽灵字色）整体降透明度到 .42，
        // 不再切灰底灰字；禁用配色与阴影由各 variant 的显式 token 负责，这里只统一光标。
        'disabled:cursor-not-allowed disabled:shadow-none',
        VARIANTS[variant],
        SIZES[size],
        className,
      )}
      {...rest}
    />
  )
}
