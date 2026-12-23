import type { DramaEpisode, StageKey, StageTone } from './types'
import { STAGE_KEYS } from './types'

/**
 * 剧集不变量：单集生产阶段（六段进度点）的投影与集级派生。
 *
 * 拥有的不变量：给定一集的阶段色调，派生它停在哪一段、是否就绪、成片 / 镜头进度是多少。
 */

/** 剧集四段进度点色调（按声明顺序投影）。 */
export function episodeStageTones(episode: DramaEpisode): StageTone[] {
  return STAGE_KEYS.map((key) => episode.stages[key])
}

/** 派生剧集当前活跃阶段键，供侧栏展示真实阶段标签。 */
export function episodeActiveStage(episode: DramaEpisode): StageKey {
  for (const tone of ['error', 'review', 'active', 'ready'] as const) {
    const matched = STAGE_KEYS.find((key) => episode.stages[key] === tone)
    if (matched) return matched
  }
  for (let i = STAGE_KEYS.length - 1; i >= 0; i -= 1) {
    const key = STAGE_KEYS[i]!
    if (episode.stages[key] === 'done') return key
  }
  return 'script'
}

/** 从当前单一阶段键派生六段色调（供详情顶栏四段 pips 使用）。 */
export function tonesForStage(stage: StageKey): StageTone[] {
  const activeIndex = STAGE_KEYS.indexOf(stage)
  if (activeIndex < 0) return STAGE_KEYS.map(() => 'idle')
  return STAGE_KEYS.map((_, index) => {
    if (index < activeIndex) return 'done'
    if (index === activeIndex) return stage === 'done' ? 'done' : 'active'
    return 'idle'
  })
}

/** 剧集成片 / 镜头进度。 */
export function episodeProgress(episode: DramaEpisode): { done: number; total: number } {
  return { done: episode.finalCount, total: episode.totalShots }
}

/** 剧集关键词过滤（集号 / 标题，大小写不敏感）。 */
export function filterEpisodes(episodes: DramaEpisode[], query: string): DramaEpisode[] {
  const keyword = query.trim().toLowerCase()
  if (keyword === '') return episodes
  return episodes.filter((episode) =>
    [episode.title, String(episode.number)].some((field) => field.toLowerCase().includes(keyword)),
  )
}

/** 段进度点是否全部就绪（纯派生，供视图决定主操作可用性）。 */
export function episodeReady(episode: DramaEpisode): boolean {
  return episodeStageTones(episode).every((tone) => tone === 'done' || tone === 'ready')
}

/** 阶段键只读列表（避免视图层硬编码顺序分支）。 */
export function stageKeys(): readonly StageKey[] {
  return STAGE_KEYS
}
