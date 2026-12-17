import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'

/**
 * 快捷选项卡片：助手末尾编号选项变成可点卡片，点击回填草稿。
 */

export interface AgentQuestionBarProps {
  options: readonly string[]
  onPick: (text: string) => void
}

export function AgentQuestionBar({ options, onPick }: AgentQuestionBarProps) {
  const t = useT()
  if (options.length === 0) return null

  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-caption text-muted">{t('agent.message.question.label')}</span>
      <div className="flex flex-wrap gap-1.5">
        {options.map((option, index) => (
          <button
            key={`${option}-${index}`}
            type="button"
            onClick={() => onPick(option)}
            className={cn(
              'rounded-md border border-line-subtle bg-surface px-2.5 py-1.5 text-caption text-fg',
              'transition-colors hover:bg-line-subtle',
            )}
          >
            {option}
          </button>
        ))}
      </div>
    </div>
  )
}
