import * as SwitchPrimitive from '@radix-ui/react-switch'
import type { ComponentPropsWithoutRef, Ref } from 'react'
import { cn } from './cn'

/**
 * 开关（Radix Switch 原语，键盘/无障碍由原语负责）。
 *
 * 外观对齐老项目 globals 覆盖层那对"开/关"轨色：
 * 开 #16a34a（dark #22c55e）/ hover 加深；关 #b8b8b8（dark #525252）；
 * 手柄白色（dark 开态 #071a0f），0 1px 2px rgba(0,0,0,.2) 接触阴影；
 * focus outline 2px / offset 2。轨色双态无法用现有单色 token 表达，走 W3 补的 switch token。
 *
 * 尺寸未在老覆盖层给出显式规格，取 antd 默认 md 44×22 / sm 36×20。
 */
export interface SwitchProps extends Omit<ComponentPropsWithoutRef<typeof SwitchPrimitive.Root>, 'children' | 'asChild'> {
  size?: 'md' | 'sm'
  /** React 19 ref 作为普通 prop。 */
  ref?: Ref<HTMLButtonElement>
}

const SIZES: Record<
  NonNullable<SwitchProps['size']>,
  { root: string; thumb: string; off: string; on: string }
> = {
  md: {
    root: 'h-[22px] w-11',
    thumb: 'size-[18px]',
    off: 'data-[state=unchecked]:translate-x-[2px]',
    on: 'data-[state=checked]:translate-x-[24px]',
  },
  sm: {
    root: 'h-5 w-9',
    thumb: 'size-[14px]',
    off: 'data-[state=unchecked]:translate-x-[3px]',
    on: 'data-[state=checked]:translate-x-[19px]',
  },
}

export function Switch({ size = 'md', className, ...rest }: SwitchProps) {
  const spec = SIZES[size]
  return (
    <SwitchPrimitive.Root
      className={cn(
        'relative inline-flex shrink-0 cursor-pointer items-center rounded-full border-0 transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
        'data-[state=unchecked]:bg-switch-off data-[state=unchecked]:hover:bg-switch-off-hover',
        'data-[state=checked]:bg-switch-on data-[state=checked]:hover:bg-switch-on-hover',
        'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus',
        'disabled:cursor-not-allowed disabled:opacity-100 disabled:bg-control-surface-disabled',
        spec.root,
        className,
      )}
      {...rest}
    >
      <SwitchPrimitive.Thumb
        className={cn(
          'pointer-events-none block rounded-full bg-switch-thumb-off shadow-xs transition-transform duration-[var(--motion-dur-fast)] ease-out-soft',
          'data-[state=checked]:bg-switch-thumb-on',
          spec.thumb,
          spec.off,
          spec.on,
        )}
      />
    </SwitchPrimitive.Root>
  )
}
