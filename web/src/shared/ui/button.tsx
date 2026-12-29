import type { ButtonHTMLAttributes, ReactNode, Ref } from 'react'
import { cn } from './cn'

/**
 * 按钮：外观对齐老项目 `styles/button-tokens.css` + globals 覆盖层（墨色单色体系）。
 * 所有配色来自 `--bc-*` 语义 token 投影，没有调色板类，也没有色值字面量。
 * 深/浅色由 token 决定，组件里不出现 `dark:` 分支。
 *
 * 尺寸口径：light 档 sm/md/lg = 30/36/42，dark 档 28/34/40；两端都从 `--control-h*`
 * 语义尺寸派生，不在组件里写死裸像素。
 */
export type ButtonVariant = 'default' | 'outline' | 'ghost' | 'subtle' | 'danger'
export type ButtonSize = 'sm' | 'md' | 'lg' | 'icon' | 'icon-sm'

const VARIANTS: Record<ButtonVariant, string> = {
  // 主实心：实底 → hover → active；fg 固定反色；质感阴影取老 button-tokens.css。
// 禁用落显式禁用底 + 可读 muted 字（G34：不再整钮 opacity 压暗——会把前景与底色一起压灰）。
  default:
    'border border-transparent bg-accent text-accent-fg hover:bg-accent-hover active:bg-accent-active shadow-button-primary active:shadow-button-primary-active disabled:border-line-subtle disabled:bg-control-surface-disabled disabled:text-muted disabled:shadow-none disabled:hover:bg-control-surface-disabled disabled:active:bg-control-surface-disabled',
  // 次/描边：实体键，1px 细线 + 上下微纹理；hover/active/fg 对齐老 button-tokens.css 次要按钮一组
  outline:
    'bc-texture bg-button-secondary text-button-secondary-fg border border-button-secondary-border hover:border-button-secondary-border-hover hover:bg-button-secondary-hover active:bg-button-secondary-active shadow-button-secondary active:shadow-none disabled:bg-button-secondary disabled:text-muted disabled:border-line-subtle disabled:shadow-none disabled:hover:bg-button-secondary disabled:hover:border-line-subtle disabled:active:bg-button-secondary',
  // 幽灵：透明底，只在 hover/active 出现底色；禁用保留透明底并降为可读 muted 字
  ghost:
    'bg-transparent text-button-ghost-fg border border-transparent hover:bg-button-ghost-hover-bg hover:text-button-ghost-hover-fg active:bg-button-ghost-active-bg active:text-button-ghost-hover-fg disabled:bg-transparent disabled:text-muted disabled:hover:bg-transparent disabled:hover:text-muted disabled:active:bg-transparent',
  // 浅底（tonal）：放在已有表面里的触发器，不画边，只用一层浅底
  subtle:
'bg-button-tonal text-fg border border-transparent hover:bg-button-tonal-hover-bg active:bg-control-surface-active disabled:bg-control-surface-disabled disabled:text-muted disabled:hover:bg-control-surface-disabled disabled:active:bg-control-surface-disabled',
  // 危险：独立红阶（老 button-tokens.css / primary-buttons.css 实心危险档）；禁用落中性禁用底 + 可读字
  danger:
    'bg-danger-solid text-danger-solid-fg border border-transparent hover:bg-danger-solid-hover active:bg-danger-solid-active shadow-button-danger active:shadow-none disabled:bg-control-surface-disabled disabled:text-muted disabled:shadow-none disabled:hover:bg-control-surface-disabled disabled:active:bg-control-surface-disabled',
}

const SIZES: Record<ButtonSize, string> = {
  sm: 'h-control-sm gap-1.5 rounded-md px-2 text-caption',
  md: 'h-control gap-1.5 rounded-md px-3 text-ui',
  lg: 'h-control-lg gap-1.5 rounded-md px-4 text-body',
  icon: 'h-control w-control justify-center',
  'icon-sm': 'h-control-sm w-control-sm justify-center',
}

export interface ButtonStyleOptions {
  variant?: ButtonVariant
  size?: ButtonSize
  className?: string
}

/**
 * 按钮视觉样式单一真源：供 `<Button>` 与按钮外观的 `<Link>` 共用，
 * 避免各处手写圆角 / 边框 / hover 导致样式漂移。
 */
export function buttonVariants({
  variant = 'outline',
  size = 'md',
  className,
}: ButtonStyleOptions = {}): string {
  return cn(
    'inline-flex shrink-0 select-none items-center font-medium transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
    // 老项目 icon 口径：16px / stroke 1.75；图标侧光学内边距 -2px（老 unified-buttons.css:89-91）。
    '[&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:stroke-[1.75] [&>svg:first-child:not(:only-child)]:-ml-0.5',
    // 持久选择态（老 globals.css `.ant-btn[aria-pressed="true"]`）：软选中底 + selected 前景，
    // 不把反相主按钮色复用到普通选中态；hover/active 走 selected-hover/active。
    'aria-pressed:border-transparent aria-pressed:bg-control-selected-bg aria-pressed:text-control-selected-fg aria-pressed:shadow-none',
    'aria-pressed:hover:bg-control-selected-hover aria-pressed:hover:text-control-selected-fg aria-pressed:active:bg-control-selected-active aria-pressed:active:text-control-selected-fg',
    'aria-pressed:disabled:bg-control-surface-disabled aria-pressed:disabled:text-muted',
    // disabled：统一显式禁用配色（bg-control-surface-disabled + text-muted）与去阴影，
    // 不再用整钮 opacity 压暗（G34）——前景色与底色各自有 token，保证可读对比。
    'disabled:cursor-not-allowed disabled:shadow-none',
    VARIANTS[variant],
    SIZES[size],
    className,
  )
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
  return <button type={type} className={buttonVariants({ variant, size, className })} {...rest} />
}
