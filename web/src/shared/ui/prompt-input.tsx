import {
  createContext,
  useContext,
  useLayoutEffect,
  useRef,
  useState,
  type ChangeEvent,
  type ComponentProps,
  type KeyboardEvent,
  type MouseEventHandler,
  type ReactNode,
  type RefObject,
} from 'react'
import { cn } from './cn'
import { Tooltip } from './tooltip'

interface PromptInputContextValue {
  isLoading: boolean
  value: string
  setValue: (value: string) => void
  maxHeight: number | string
  onSubmit?: () => void
  disabled: boolean
  textareaRef: RefObject<HTMLTextAreaElement | null>
}

const PromptInputContext = createContext<PromptInputContextValue | null>(null)

function usePromptInput(): PromptInputContextValue {
  const context = useContext(PromptInputContext)
  if (!context) throw new Error('PromptInput parts must be rendered inside PromptInput')
  return context
}

/** 双层倒角输入外壳（单源 `.bc-bezel-shell`）：与内层 `PromptInput` 的 `.bc-bezel-core` 成对使用。 */
export function InputBezel({ className, children, ...props }: ComponentProps<'div'>) {
  return (
    <div className={cn('bc-bezel-shell w-full motion-reduce:transition-none', className)} {...props}>
      {children}
    </div>
  )
}

export interface PromptInputProps extends ComponentProps<'div'> {
  isLoading?: boolean
  value?: string
  onValueChange?: (value: string) => void
  maxHeight?: number | string
  onSubmit?: () => void
  disabled?: boolean
}

export function PromptInput({
  className,
  isLoading = false,
  maxHeight = 240,
  value,
  onValueChange,
  onSubmit,
  children,
  disabled = false,
  onClick,
  ...props
}: PromptInputProps) {
  const [internalValue, setInternalValue] = useState(value ?? '')
  const textareaRef = useRef<HTMLTextAreaElement>(null)
  const handleChange = (next: string) => {
    setInternalValue(next)
    onValueChange?.(next)
  }
  const handleClick: MouseEventHandler<HTMLDivElement> = (event) => {
    if (!disabled) textareaRef.current?.focus()
    onClick?.(event)
  }
  return (
    <PromptInputContext.Provider
      value={{
        isLoading,
        value: value ?? internalValue,
        setValue: onValueChange ?? handleChange,
        maxHeight,
        onSubmit,
        disabled,
        textareaRef,
      }}
    >
      <div
        onClick={handleClick}
        className={cn(
          'bc-bezel-core cursor-text p-2 transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
          disabled && 'cursor-not-allowed border-line-subtle bg-control-surface-disabled shadow-none',
          className,
        )}
        {...props}
      >
        {children}
      </div>
    </PromptInputContext.Provider>
  )
}

export type PromptInputTextareaProps = ComponentProps<'textarea'> & {
  disableAutosize?: boolean
}

export function PromptInputTextarea({
  className,
  onKeyDown,
  disableAutosize = false,
  ...props
}: PromptInputTextareaProps) {
  const { value, setValue, maxHeight, onSubmit, disabled, textareaRef } = usePromptInput()
  const adjustHeight = (element: HTMLTextAreaElement | null) => {
    if (!element || disableAutosize) return
    element.style.height = 'auto'
    element.style.height =
      typeof maxHeight === 'number'
        ? `${Math.min(element.scrollHeight, maxHeight)}px`
        : `min(${element.scrollHeight}px, ${maxHeight})`
  }
  useLayoutEffect(() => {
    adjustHeight(textareaRef.current)
    // The textarea ref is stable; height only follows its value/max.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [value, maxHeight, disableAutosize])
  const handleChange = (event: ChangeEvent<HTMLTextAreaElement>) => {
    adjustHeight(event.target)
    setValue(event.target.value)
  }
  const handleKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
      event.preventDefault()
      onSubmit?.()
    }
    onKeyDown?.(event)
  }
  return (
    <textarea
      ref={(element) => {
        textareaRef.current = element
        adjustHeight(element)
      }}
      value={value}
      onChange={handleChange}
      onKeyDown={handleKeyDown}
      rows={1}
      disabled={disabled}
      className={cn(
        'min-h-11 w-full resize-none border-none bg-transparent px-2 py-2 text-body leading-[var(--lh-body)] text-fg outline-none placeholder:text-faint focus-visible:outline-none disabled:cursor-not-allowed disabled:text-muted',
        className,
      )}
      {...props}
    />
  )
}

export function PromptInputActions({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('flex items-center gap-2', className)} {...props} />
}

export interface PromptInputActionProps {
  className?: string
  tooltip: string
  children: ReactNode
  side?: 'top' | 'right' | 'bottom' | 'left'
}

export function PromptInputAction({ tooltip, children, className, side = 'top' }: PromptInputActionProps) {
  const { disabled } = usePromptInput()
  return (
    <Tooltip label={disabled ? '' : tooltip} side={side}>
      <span className={cn('inline-flex', className)}>{children}</span>
    </Tooltip>
  )
}
