import type { InputHTMLAttributes, Ref } from 'react'
import { cn } from './cn'

/**
 * 输入框：统一单层材质——背景 6% → hover 10% → focus 12%，外壳 1px 细线 +
 * 顶部内高光；不再叠第二层边框或投影。radius 8（--r-md），字号 13（--fs-ui）。
 *
 * 颜色全部走 `--bc-*` token 投影；键盘聚焦由 `.bc-field:focus-visible` 统一表达。
 */
export interface InputProps extends InputHTMLAttributes<HTMLInputElement> {
  /** React 19 ref 作为普通 prop。 */
  ref?: Ref<HTMLInputElement>
  /** 控件底色：默认叠层；sunken 用于 raised 表面；bare 对齐 legacy 透明搜索框。 */
  surface?: 'control' | 'sunken' | 'bare'
}

export function Input({ className, surface = 'control', ...rest }: InputProps) {
  return (
    <input
      className={cn(
        'h-control w-full rounded-md bc-field border border-line px-3 text-ui text-fg placeholder:text-faint hover:border-line-strong focus:border-line-strong focus-visible:border-line-strong',
        surface === 'sunken'
          ? 'bg-surface shadow-none hover:bg-surface-hover focus:bg-sunken disabled:bg-surface disabled:hover:bg-surface disabled:focus:bg-surface'
          : surface === 'bare'
            ? 'bg-transparent shadow-none hover:bg-control-surface focus:bg-surface disabled:bg-control-surface-disabled disabled:hover:bg-control-surface-disabled disabled:focus:bg-control-surface-disabled'
            : 'bg-control-surface hover:bg-control-surface-hover focus:bg-control-surface-active disabled:bg-control-surface-disabled disabled:hover:bg-control-surface-disabled disabled:focus:bg-control-surface-disabled',
        'disabled:text-muted disabled:cursor-not-allowed',
        className,
      )}
      {...rest}
    />
  )
}
