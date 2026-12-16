import type { TextareaHTMLAttributes } from 'react'
import { cn } from './cn'

/** 多行输入：与 Input 同一套 token，便于节点内嵌编辑与属性面板共用。 */
export function Textarea({ className, ...rest }: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return (
    <textarea
      className={cn(
        'w-full resize-none rounded-md border border-line bg-sunken p-2 text-ui leading-[var(--lh-body)] text-fg placeholder:text-faint transition-colors duration-[var(--motion-dur-fast)] focus-visible:border-accent',
        className,
      )}
      {...rest}
    />
  )
}