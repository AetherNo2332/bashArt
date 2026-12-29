import { ArrowUpRight, Clapperboard, Film, NotebookPen } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'

/**
 * 对话空态欢迎区：品牌占位标 + 标题 / 描述 + 三张起步卡片。
 * 起步卡点击只回填草稿，不直接提交；文案全部走 messages。
 * 尺寸 / 间距对齐老 `.agent-welcome*`。
 */

interface WelcomePrompt {
  icon: typeof NotebookPen
  titleKey: MessageKey
  subtitleKey: MessageKey
  textKey: MessageKey
}

const PROMPTS: readonly WelcomePrompt[] = [
  { icon: NotebookPen, titleKey: 'agent.welcome.prompt1.title', subtitleKey: 'agent.welcome.prompt1.subtitle', textKey: 'agent.welcome.prompt1.text' },
  { icon: Clapperboard, titleKey: 'agent.welcome.prompt2.title', subtitleKey: 'agent.welcome.prompt2.subtitle', textKey: 'agent.welcome.prompt2.text' },
  { icon: Film, titleKey: 'agent.welcome.prompt3.title', subtitleKey: 'agent.welcome.prompt3.subtitle', textKey: 'agent.welcome.prompt3.text' },
]

export interface AgentWelcomeProps {
  descriptionKey: string
  onPick: (text: string) => void
  /** 技能能力启用时才提示「缺失技能将加入技能库」。 */
  showFootnote?: boolean
}

export function AgentWelcome({ descriptionKey, onPick, showFootnote = true }: AgentWelcomeProps) {
  const t = useT()

  return (
    <section className="flex min-h-full flex-col items-center justify-center px-6 py-6 text-center">
      <div className="flex min-w-0 flex-col items-center text-center">
        <div className="grid size-[52px] place-items-center rounded-2xl bg-sunken">
          <NotebookPen className="size-6 text-muted" />
        </div>
        <h2 className="mt-5 text-title font-medium tracking-[-0.03em] leading-1.5 text-wrap-balance text-fg">
          {t('agent.welcome.title')}
        </h2>
        <p className="mt-2 text-caption leading-1.7 text-muted">{t(descriptionKey as MessageKey)}</p>
      </div>

      <div className="grid w-full max-w-[360px] gap-1 mt-8">
        {PROMPTS.map((prompt) => {
          const Icon = prompt.icon
          return (
            <button
              key={prompt.textKey}
              type="button"
              onClick={() => onPick(t(prompt.textKey))}
              className="flex min-w-0 items-center gap-4 rounded-2xl border-0 bg-transparent px-4 py-3 text-left text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:bg-line-subtle hover:text-fg focus-visible:outline-2 focus-visible:outline-[var(--bc-focus)]"
            >
              <Icon className="size-5 shrink-0 stroke-[1.5]" />
              <span className="min-w-0 flex-1">
                <strong className="block text-body font-normal leading-1.6 text-fg">{t(prompt.titleKey)}</strong>
                <small className="mt-0.5 block text-label leading-1.6 text-muted">{t(prompt.subtitleKey)}</small>
              </span>
              <ArrowUpRight className="size-4 shrink-0 opacity-60" />
            </button>
          )
        })}
      </div>

      {showFootnote ? <p className="mt-6 text-label text-muted">{t('agent.welcome.footnote')}</p> : null}
    </section>
  )
}
