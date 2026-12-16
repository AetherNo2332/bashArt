import type { InputHTMLAttributes } from 'react'
import { cn } from './cn'

/** 输入框：底/描边/文字全部来自语义 token。 */
export function Input({ className, ...rest }: InputHTMLAttributes<HTMLInputElement>) {
  return (
    <input
      className={cn(
        'h-8 w-full rounded-md border border-line bg-sunken px-2 text-ui text-fg placeholder:text-faint transition-colors duration-[var(--motion-dur-fast)] focus-visible:border-accent',
        className,
      )}
      {...rest}
    />
  )
}