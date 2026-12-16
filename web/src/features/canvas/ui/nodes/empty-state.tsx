import type { JSX } from 'react'
import type { LucideIcon } from 'lucide-react'

/**
 * 节点空态原子：图标 + 文案，媒体三类（image / video / audio）共用。
 * 不画外壳、不画边框；留白 / 透明度 / 文案尺寸由各类型经 class 传入。
 */
export interface EmptyStateProps {
  icon: LucideIcon
  label: string
  iconSize?: number
  /** 图标底座 class（不传则图标直接居中）。 */
  baseClassName?: string
  iconClassName?: string
  labelClassName?: string
}

export function EmptyState(props: EmptyStateProps): JSX.Element {
  const { icon: Icon, label, iconSize = 18, baseClassName, iconClassName, labelClassName } = props

  return (
    <div className="flex h-full min-h-0 flex-col items-center justify-center gap-3 p-3 text-center">
      {baseClassName ? (
        <div className={`flex items-center justify-center ${baseClassName}`}>
          <Icon size={iconSize} aria-hidden className={iconClassName} />
        </div>
      ) : (
        <Icon size={iconSize} aria-hidden className={iconClassName} />
      )}
      <span className={labelClassName}>{label}</span>
    </div>
  )
}
