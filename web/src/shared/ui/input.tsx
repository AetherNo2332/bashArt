import type { InputHTMLAttributes, Ref } from 'react'
import { cn } from './cn'

/**
 * 输入框：对齐老项目 Input/InputNumber 覆盖层——
 * 透明前景叠加（6% → hover 10% → focus 12%），无实底色、border transparent、
 * focus 无阴影无光圈（靠底色深浅表达），radius 8（--r-md），字号 13（--fs-ui）。
 *
 * 颜色全部走 `--bc-*` token 投影；focus-visible 的全局 outline 在此显式关掉。
 */
export interface InputProps extends InputHTMLAttributes<HTMLInputElement> {
  /** React 19 ref 作为普通 prop。 */
  ref?: Ref<HTMLInputElement>
}

export function Input({ className, ...rest }: InputProps) {
  return (
    <input
      className={cn(
        'h-control w-full rounded-md bc-field border border-transparent bg-control-surface px-3 text-ui text-fg',
        'placeholder:text-faint',
        'transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
        'hover:bg-control-surface-hover focus:bg-control-surface-active focus:shadow-none focus-visible:border-transparent',
        'disabled:bg-control-surface-disabled disabled:text-muted disabled:cursor-not-allowed',
        className,
      )}
      {...rest}
    />
  )
}
