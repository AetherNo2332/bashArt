import { cn } from '@/shared/ui/cn'
import { episodeStageTones, tonesForStage } from '../../model/episodes.rules'
import type { DramaEpisode, StageKey, StageTone } from '../../model/types'

const TONE_CLASS: Record<StageTone, string> = {
  idle: 'bg-line-strong',
  active: 'bg-accent',
  done: 'bg-success',
  review: 'bg-warning',
  error: 'bg-danger',
  ready: 'bg-accent',
}

/** 四段进度点（剧本 / 段提示词 / 视频 / 成片），把内部确认与完成态折叠进对应段。 */
export function StagePips({ episode, stage }: { episode?: DramaEpisode; stage?: StageKey }) {
  const tones = episode ? episodeStageTones(episode) : stage ? tonesForStage(stage) : []
  const at = (index: number): StageTone => tones[index] ?? 'idle'
  const renderTone = at(4)
  const segments: StageTone[] = [at(0), at(1), at(3), renderTone === 'idle' ? at(5) : renderTone]
  return (
    <span className="inline-flex shrink-0 items-center gap-1" aria-hidden>
      {segments.map((tone, index) => (
        <span
          key={index}
          className={cn(
            'h-1 w-3.5 origin-left rounded-full transition-colors duration-[250ms] ease-out-soft md:h-[5px] md:w-[22px]',
            TONE_CLASS[tone],
          )}
        />
      ))}
    </span>
  )
}
