import { DRAMA_LIMITS as limits } from '@/contracts/drama-limits'
export function splitSource(text: string) {
  return text.split(/^---[ \t]*\r?$/m).map((part) => part.trim())
}
import type {
  CastItem,
  CastKind,
  DramaDraft,
  DramaEpisode,
  DramaProject,
  DramaProjectStatus,
  DramaQuote,
  InboxItem,
  InboxKind,
  QueueItem,
  QueueStatus,
  StageKey,
  StageTone,
} from './types'
import { CAST_KINDS, STAGE_KEYS } from './types'

/** 列表筛选口径：状态 + 关键词（匹配标题）。 */
export interface ProjectFilter {
  status: DramaProjectStatus | 'all'
  keyword: string
}

export function emptyProjectFilter(): ProjectFilter {
  return { status: 'all', keyword: '' }
}

/** 按状态 + 关键词过滤项目；空关键词不参与匹配。 */
export function filterProjects(projects: DramaProject[], filter: ProjectFilter): DramaProject[] {
  const keyword = filter.keyword.trim().toLowerCase()
  return projects.filter((project) => {
    if (filter.status !== 'all' && project.status !== filter.status) return false
    if (keyword === '') return true
    return project.title.toLowerCase().includes(keyword)
  })
}

/** 按更新时间倒序（本地排序，不改变服务端真源顺序）。 */
export function sortProjects(projects: DramaProject[]): DramaProject[] {
  return [...projects].sort((a, b) => b.updatedAt - a.updatedAt)
}

/** 各状态计数（筛选徽标用；含 `all` 总数）。 */
export function countByStatus(
  projects: DramaProject[],
): Record<DramaProjectStatus | 'all', number> {
  const counts: Record<DramaProjectStatus | 'all', number> = {
    all: projects.length,
    draft: 0,
    running: 0,
    paused: 0,
    completed: 0,
  }
  for (const project of projects) counts[project.status] += 1
  return counts
}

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

/** 设定条目按分组归一（顺序由 CAST_KINDS 声明）。 */
export function groupCast(cast: CastItem[]): Record<CastKind, CastItem[]> {
  const groups: Record<CastKind, CastItem[]> = {
    character: [],
    prop: [],
    scene: [],
    look: [],
  }
  for (const item of cast) groups[item.kind].push(item)
  return groups
}

/** 表单草稿未满足的提交条件（机器码，文案归 messages）。 */
export type DraftIssue = 'invalidSplit' | 'invalidTitle' | 'titleEmpty' | 'sourceEmpty'

export function draftIssues(draft: DramaDraft): DraftIssue[] {
  const issues: DraftIssue[] = []
  if (draft.title.trim() === '') issues.push('titleEmpty')
  if (draft.sourceText.trim() === '') issues.push('sourceEmpty')
  if ([...draft.title.trim()].length > limits.maxNameChars) issues.push('invalidTitle')
  const parts = splitSource(draft.sourceText)
  if (
    !Number.isInteger(draft.chaptersPerEpisode) ||
    draft.chaptersPerEpisode < limits.minChapters ||
    draft.chaptersPerEpisode > limits.maxEpisodeChapters ||
    parts.length > limits.maxChapters ||
    parts.some((part) => !part || [...part].length > limits.maxEpisodeChars) ||
    [...draft.sourceText].length > limits.maxBookChars
  )
    issues.push('invalidSplit')
  return issues
}

/** 可创建：按表单约束校验。报价由独立能力提供。 */
export function canCreate(draft: DramaDraft, quote: DramaQuote): boolean {
  void quote
  return draftIssues(draft).length === 0
}

/** 初始草稿：默认按章分集、9:16、样片审阅；模型 / 预算留空待目录接入。 */
export function initialDraft(): DramaDraft {
  return {
    title: '',
    sourceFormat: 'novel',
    sourceText: '',
    splitMode: 'byChapter',
    chaptersPerEpisode: 1,
    selectedChapterIds: [],
    ratio: '9:16',
    episodeDuration: 60,
    dialogueLanguage: 'zh-CN',
    rhythm: 'sequential',
    continuity: 'lastFrame',
    modelId: null,
    budgetCap: null,
    reviewMode: 'sample',
  }
}

/** 报价暂不可用占位（B-03）。 */
export function unavailableQuote(): DramaQuote {
  return { known: false, episodeCount: null, creditsMin: null, creditsMax: null }
}

/** 队列展示顺序：进行中 → 排队 → 失败 → 取消 → 已完成。 */
const QUEUE_ORDER: Record<QueueStatus, number> = {
  running: 0,
  queued: 1,
  failed: 2,
  canceled: 3,
  succeeded: 4,
}

export function sortQueue(queue: QueueItem[]): QueueItem[] {
  return [...queue].sort((a, b) => QUEUE_ORDER[a.status] - QUEUE_ORDER[b.status])
}

/** 与 Tag tone 对齐的中性语义色（model 不引用 shared/ui，映射在视图层完成）。 */
export type DramaTone = 'default' | 'success' | 'warning' | 'danger' | 'info'

export function projectStatusTone(status: DramaProjectStatus): DramaTone {
  switch (status) {
    case 'running':
      return 'info'
    case 'paused':
      return 'warning'
    case 'completed':
      return 'success'
    case 'draft':
      return 'default'
  }
}

export function inboxTone(kind: InboxKind): DramaTone {
  switch (kind) {
    case 'mediaReady':
      return 'info'
    case 'review':
      return 'warning'
    case 'error':
      return 'danger'
    case 'paused':
      return 'warning'
    case 'castingFailed':
      return 'danger'
    case 'segmentFailed':
      return 'danger'
  }
}

export function queueStatusTone(status: QueueStatus): DramaTone {
  switch (status) {
    case 'queued':
      return 'default'
    case 'running':
      return 'info'
    case 'succeeded':
      return 'success'
    case 'failed':
      return 'danger'
    case 'canceled':
      return 'default'
  }
}

/** 收件箱未处理计数（待处理视图角标用）。 */
export function inboxCount(inbox: InboxItem[]): number {
  return inbox.length
}

/** 段进度点是否全部就绪（纯派生，供视图决定主操作可用性）。 */
export function episodeReady(episode: DramaEpisode): boolean {
  return episodeStageTones(episode).every((tone) => tone === 'done' || tone === 'ready')
}

/** 阶段键只读列表（避免视图层硬编码顺序分支）。 */
export function stageKeys(): readonly StageKey[] {
  return STAGE_KEYS
}

/** 设定分组只读列表。 */
export function castKinds(): readonly CastKind[] {
  return CAST_KINDS
}

export const PROJECT_STATUSES = ['running', 'paused', 'completed', 'draft'] as const
export function projectStatusKey(status: DramaProjectStatus) {
  return (
    {
      running: 'drama.status.running',
      paused: 'drama.status.paused',
      draft: 'drama.status.draft',
      completed: 'drama.status.completed',
    } as const
  )[status]
}

/** 卡片进度只在作品摘要带有真实集计数时计算，不用 0 伪造未知进度。 */
export function projectProgress(project: DramaProject): number | null {
  if (
    project.doneEpisodes === undefined ||
    project.totalEpisodes === undefined ||
    project.totalEpisodes <= 0
  ) {
    return null
  }
  return Math.max(
    0,
    Math.min(100, Math.round((project.doneEpisodes / project.totalEpisodes) * 100)),
  )
}
const errors = {
  'drama.feature_disabled': 'featureDisabled',
  'drama.denied': 'denied',
  'drama.unauthenticated': 'unauthenticated',
  'drama.conflict': 'conflict',
  'drama.insufficient_balance': 'insufficientBalance',
  'drama.not_found': 'notFound',
  'drama.invalid': 'validation',
  'drama.too_large': 'tooLarge',
  'drama.deferred': 'deferred',
  'drama.unavailable': 'unavailable',
} as const
export function failureReason(error: unknown): import('./ports').DramaFailureReason {
  const code = error && typeof error === 'object' && 'code' in error ? error.code : undefined
  return typeof code === 'string' && Object.hasOwn(errors, code)
    ? errors[code as keyof typeof errors]
    : 'unknown'
}
export function lifecycle(status: DramaProjectStatus) {
  return ({ draft: 'start', running: 'pause', paused: 'resume', completed: null } as const)[status]
}
export function episodeActions(
  mode: import('./types').Settings['mode'],
  episode: import('./types').Context['episode'],
) {
  const index = STAGE_KEYS.indexOf(episode.stage)
  const scope =
    episode.stage !== 'confirm'
      ? undefined
      : mode === 'episode_confirm'
        ? 'episode'
        : mode === 'sample_confirm' && episode.index === 1
          ? 'sample'
          : undefined
  return { next: index < 0 ? undefined : STAGE_KEYS[index + 1], scope } as const
}
export function promptText(json: string): string | null {
  try {
    const value = JSON.parse(json)?.prompt
    return typeof value === 'string' ? value : null
  } catch {
    return null
  }
}
