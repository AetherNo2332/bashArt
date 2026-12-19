import type { ReactNode } from 'react'
import { Button, type ButtonProps } from './button'
import { cn } from './cn'

export interface PromptSuggestionProps extends Omit<ButtonProps, 'children'> {
  children?: ReactNode
  highlight?: string
}

/** Legacy prompt suggestion button with optional case-insensitive first-match highlight. */
export function PromptSuggestion({
  children,
  highlight,
  className,
  variant = 'outline',
  size = 'lg',
  ...props
}: PromptSuggestionProps) {
  const content = typeof children === 'string' ? children : ''
  const trimmed = highlight?.trim() ?? ''
  if (trimmed === '') {
    return (
      <Button variant={variant} size={size} className={cn('rounded-full', className)} {...props}>
        {children}
      </Button>
    )
  }
  if (!content) {
    return (
      <Button
        variant="ghost"
        size="sm"
        className={cn('w-full justify-start rounded-xl py-2 hover:bg-accent-soft', className)}
        {...props}
      >
        {children}
      </Button>
    )
  }
  const index = content.toLowerCase().indexOf(trimmed.toLowerCase())
  if (index === -1) {
    return (
      <Button
        variant="ghost"
        size="sm"
        className={cn('w-full justify-start gap-0 rounded-xl py-2 hover:bg-accent-soft', className)}
        {...props}
      >
        <span className="whitespace-pre-wrap text-muted">{content}</span>
      </Button>
    )
  }
  return (
    <Button
      variant="ghost"
      size="sm"
      className={cn('w-full justify-start gap-0 rounded-xl py-2 hover:bg-accent-soft', className)}
      {...props}
    >
      <span className="whitespace-pre-wrap text-muted">{content.slice(0, index)}</span>
      <span className="whitespace-pre-wrap font-medium text-fg">{content.slice(index, index + trimmed.length)}</span>
      <span className="whitespace-pre-wrap text-muted">{content.slice(index + trimmed.length)}</span>
    </Button>
  )
}
