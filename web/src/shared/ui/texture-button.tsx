import { cva } from 'class-variance-authority'
import type { ButtonHTMLAttributes, ReactNode, Ref } from 'react'
import { cn } from './cn'

const outerVariants = cva(
  'bc-texture-button group/texture-button inline-flex shrink-0 cursor-pointer whitespace-nowrap p-px transition-colors duration-150 ease-out-soft focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus disabled:cursor-not-allowed',
  {
    variants: {
      variant: {
        primary: '',
        accent: '',
        destructive: '',
        secondary: '',
        minimal: '',
        icon: '',
      },
      size: {
        sm: 'rounded-md',
        default: 'rounded-lg',
        lg: 'rounded-xl',
        icon: 'rounded-full',
      },
    },
    defaultVariants: { variant: 'primary', size: 'default' },
  },
)

const innerVariants = cva(
  'bc-texture-button-inner flex h-full w-full items-center justify-center gap-2 font-medium transition-colors duration-150 ease-out-soft',
  {
    variants: {
      size: {
        sm: 'h-7 rounded-[5px] px-3 text-caption',
        default: 'h-9 rounded-[7px] px-4 text-ui',
        lg: 'h-10 rounded-[11px] px-4 text-body',
        icon: 'size-8 rounded-full p-1',
      },
    },
    defaultVariants: { size: 'default' },
  },
)

export type TextureButtonVariant = 'primary' | 'accent' | 'destructive' | 'secondary' | 'minimal' | 'icon'
export type TextureButtonSize = 'default' | 'sm' | 'lg' | 'icon'

export interface TextureButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: TextureButtonVariant
  size?: TextureButtonSize
  innerClassName?: string
  children?: ReactNode
  ref?: Ref<HTMLButtonElement>
}

/** Cult UI Texture Button ported with greenfield semantic tokens. */
export function TextureButton({
  variant = 'primary',
  size = 'default',
  className,
  innerClassName,
  children,
  type = 'button',
  ...props
}: TextureButtonProps) {
  return (
    <button
      type={type}
      data-variant={variant}
      data-size={size}
      className={cn(outerVariants({ variant, size }), className)}
      {...props}
    >
      <span className={cn(innerVariants({ size }), innerClassName)}>{children}</span>
    </button>
  )
}
