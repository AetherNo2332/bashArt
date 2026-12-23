import type { TextareaHTMLAttributes, Ref } from 'react'
import { cn } from './cn'

/**
 * 多行输入：与 Input 同一套单层材质 token（1px 细线 + 内高光 + 状态底色），
 * 便于节点内嵌编辑与属性面板共用。radius 8 / 字号 13。
 */
export interface TextareaProps extends TextareaHTMLAttributes<HTMLTextAreaElement> {
  /** React 19 ref 作为普通 prop。 */
  ref?: Ref<HTMLTextAreaElement>
}

export function Textarea({ className, ...rest }: TextareaProps) {
  return (
    <textarea
      className={cn(
        'w-full resize-none rounded-md bc-field border border-line bg-control-surface p-3 text-ui text-fg',
        'leading-[var(--lh-body)] placeholder:text-faint',
        'hover:border-line-strong hover:bg-control-surface-hover focus:border-line-strong focus:bg-control-surface-active focus-visible:border-line-strong',
        'disabled:bg-control-surface-disabled disabled:text-muted disabled:cursor-not-allowed disabled:hover:bg-control-surface-disabled disabled:focus:bg-control-surface-disabled',
        className,
      )}
      {...rest}
    />
  )
}
