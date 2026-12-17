import { ArrowRight, HelpCircle } from 'lucide-react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import type { ReplyOption } from '../model/types'

/**
 * 提问条 / 回复选项：问题头部 + 编号选项卡片（标题 + 副文案 + 箭头）。
 * 兼容字符串选项与 ReplyOption；点击回填草稿，disabled 态不可点。
 */

export type QuestionOption = string | ReplyOption

export interface AgentQuestionBarProps {
  options: readonly QuestionOption[]
  onPick: (text: string) => void
  title?: string
  allowFreeform?: boolean
  disabled?: boolean
  showNumbers?: boolean
}

function normalize(option: QuestionOption): ReplyOption {
  return typeof option === 'string' ? { label: option } : option
}

export function AgentQuestionBar({
  options,
  onPick,
  title,
  allowFreeform = true,
  disabled = false,
  showNumbers = true,
}: AgentQuestionBarProps) {
  const t = useT()
  if (options.length === 0) return null

  return (
    <div className="mt-3 flex flex-col gap-2">
      <div className="flex items-center gap-2 px-1">
        <HelpCircle className="mt-[1px] size-3.5 shrink-0 text-accent" />
        <span className="min-w-0 flex-1 text-caption font-semibold leading-5 text-fg">
          {title ?? t('agent.message.question.label')}
        </span>
      </div>

      <div className="flex flex-col gap-2">
        {options.map((option, index) => {
          const normalized = normalize(option)
          return (
            <button
              key={`${normalized.label}-${index}`}
              type="button"
              disabled={disabled}
              onClick={() => onPick(normalized.label)}
              style={{ animationDelay: `${Math.min(index, 3) * 40}ms` }}
              className={cn(
                'group flex min-h-11 w-full animate-agent-rise items-center gap-3 rounded-lg border border-line-subtle bg-control-surface px-3 py-2 text-left',
                'transition-colors hover:border-line-strong hover:bg-control-surface-hover',
                'disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:hover:bg-control-surface-disabled disabled:hover:border-line-subtle',
              )}
            >
              {showNumbers ? (
                <span className="grid size-[22px] shrink-0 place-items-center rounded-md bg-accent-soft text-label font-semibold tabular-nums text-accent">
                  {index + 1}
                </span>
              ) : null}
              <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                <span className="min-w-0 break-words text-ui font-medium leading-[1.45] text-fg">{normalized.label}</span>
                {normalized.detail ? (
                  <span className="min-w-0 break-words text-label leading-[1.45] text-muted">{normalized.detail}</span>
                ) : null}
              </span>
              <ArrowRight className="size-3.5 shrink-0 text-muted opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100" />
            </button>
          )
        })}
      </div>

      <span className="px-1 text-label text-muted">
        {allowFreeform ? t('agent.message.question.freeform') : t('agent.message.question.locked')}
      </span>
    </div>
  )
}
