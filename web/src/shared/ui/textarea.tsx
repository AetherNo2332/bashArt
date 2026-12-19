import type { TextareaHTMLAttributes, Ref } from 'react'
import { cn } from './cn'

/**
 * 多行输入：与 Input 同一套透明前景叠加 token，便于节点内嵌编辑与属性面板共用。
 * radius 8 / 字号 13 / focus 无阴影无光圈。
 */
export interface TextareaProps extends TextareaHTMLAttributes<HTMLTextAreaElement> {
  /** React 19 ref 作为普通 prop。 */
  ref?: Ref<HTMLTextAreaElement>
}

export function Textarea({ className, ...rest }: TextareaProps) {
  return (
    <textarea
      className={cn(
        'w-full resize-none rounded-md bc-field border border-transparent bg-control-surface p-3 text-ui text-fg',
        'leading-[var(--lh-body)] placeholder:text-faint',
        'transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
        'hover:bg-control-surface-hover focus:bg-control-surface-active focus:shadow-none focus-visible:border-transparent',
        'disabled:bg-control-surface-disabled disabled:text-muted disabled:cursor-not-allowed',
        className,
      )}
      {...rest}
    />
  )
}
