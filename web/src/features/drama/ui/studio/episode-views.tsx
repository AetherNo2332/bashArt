import { Clapperboard, Image as ImageIcon, Mic } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { cn } from '@/shared/ui/cn'
import { Segmented } from '@/shared/ui/segmented'
import type { DramaEpisode } from '../../model/types'
import type { EpisodeTab } from '../../hooks/use-drama-studio'

interface EpisodeViewsProps {
  episode: DramaEpisode | null
  tab: EpisodeTab
  onTab: (tab: EpisodeTab) => void
  onOpenSegment: () => void
  unavailable: boolean
}

const TAB_ORDER: readonly EpisodeTab[] = ['script', 'storyboard', 'final']

const TAB_KEYS: Record<EpisodeTab, MessageKey> = {
  script: 'drama.studio.tab.script',
  storyboard: 'drama.studio.tab.storyboard',
  final: 'drama.studio.tab.final',
}

const EMPTY_KEY: Record<EpisodeTab, MessageKey> = {
  script: 'drama.studio.production.scriptEmpty',
  storyboard: 'drama.studio.production.storyboardEmpty',
  final: 'drama.studio.production.finalEmpty',
}

/** 单集工作区三标签：剧本 / 分镜 / 成片；段卡片占位打开段详情弹窗。 */
export function EpisodeViews({ episode, tab, onTab, onOpenSegment, unavailable }: EpisodeViewsProps) {
  const t = useT()

  if (episode === null) {
    return (
      <div className="flex flex-1 items-center justify-center text-body text-muted">
        {t('drama.studio.episode.empty')}
      </div>
    )
  }

  const tabOptions = TAB_ORDER.map((entry) => ({
    value: entry,
    label: t(TAB_KEYS[entry]),
  }))

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-ui font-medium text-fg">
          {t('drama.studio.episode.header', { number: episode.number, title: episode.title })}
        </p>
        <Segmented options={tabOptions} value={tab} onValueChange={onTab} />
      </div>

      <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-3 rounded-lg border border-dashed border-line-subtle bg-sunken px-4 py-8 text-center">
        <p className="text-body text-muted">{t(EMPTY_KEY[tab])}</p>
        <button
          type="button"
          disabled={unavailable}
          onClick={onOpenSegment}
          className={cn(
            'flex items-center gap-2 rounded-md border border-line-subtle bg-surface px-3 py-2 text-ui text-fg transition-colors',
            'hover:bg-line-subtle disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted disabled:border-line-subtle disabled:hover:bg-control-surface-disabled disabled:hover:text-muted disabled:hover:border-line-subtle',
          )}
        >
          <Clapperboard />
          {t('drama.studio.segment.title')}
        </button>
        <div className="flex items-center gap-4 text-muted">
          <span className="inline-flex items-center gap-1 text-caption">
            <ImageIcon />
            {t('drama.studio.segment.referenceImage')}
          </span>
          <span className="inline-flex items-center gap-1 text-caption">
            <Mic />
            {t('drama.studio.segment.voice')}
          </span>
        </div>
      </div>
    </div>
  )
}
