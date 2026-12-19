import { cn } from '@/shared/ui/cn'
import { episodeStageTones } from '../../model/rules'
import type { DramaEpisode, StageTone } from '../../model/types'

const TONE_CLASS: Record<StageTone, string> = {
  idle: 'bg-line-strong',
  active: 'bg-accent',
  done: 'bg-success',
  review: 'bg-warning',
  error: 'bg-danger',
  ready: 'bg-accent',
}

/** 剧集六段进度点：剧本 → 提示词 → 确认 → 视频 → 合成 → 完成。 */
export function StagePips({ episode }: { episode: DramaEpisode }) {
  const tones = episodeStageTones(episode)
  return (
    <span className="inline-flex items-center gap-1" aria-hidden>
      {tones.map((tone, index) => (
        <span
          key={index}
          className={cn('h-1 w-3.5 rounded-full', TONE_CLASS[tone])}
        />
      ))}
    </span>
  )
}
