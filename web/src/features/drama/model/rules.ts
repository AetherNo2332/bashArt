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
    inProgress: 0,
    paused: 0,
    completed: 0,
    notStarted: 0,
    needsAttention: 0,
  }
  for (const project of projects) counts[project.status] += 1
  return counts
}

/** 剧集四段进度点色调（按声明顺序投影）。 */
export function episodeStageTones(episode: DramaEpisode): StageTone[] {
  return STAGE_KEYS.map((key) => episode.stages[key])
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
    voice: [],
  }
  for (const item of cast) groups[item.kind].push(item)
  return groups
}

/** 表单草稿未满足的提交条件（机器码，文案归 messages）。 */
export type DraftIssue = 'titleEmpty' | 'sourceEmpty' | 'modelMissing'

export function draftIssues(draft: DramaDraft): DraftIssue[] {
  const issues: DraftIssue[] = []
  if (draft.title.trim() === '') issues.push('titleEmpty')
  if (draft.sourceText.trim() === '') issues.push('sourceEmpty')
  if (draft.modelId === null) issues.push('modelMissing')
  return issues
}

/** 可创建：表单条件齐备且报价已知。报价未知（B-03）时禁止提交，不造假成功链路。 */
export function canCreate(draft: DramaDraft, quote: DramaQuote): boolean {
  return draftIssues(draft).length === 0 && quote.known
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
    dialogueLanguage: '',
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
    case 'inProgress':
      return 'info'
    case 'paused':
      return 'warning'
    case 'completed':
      return 'success'
    case 'notStarted':
      return 'default'
    case 'needsAttention':
      return 'danger'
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
