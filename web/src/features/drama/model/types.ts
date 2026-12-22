import type {
  DramaWorkSettings,
  DramaEpisodeContext,
  DramaEpisodeSelection,
  DramaConfirmScope,
  DramaChapterSummary,
} from '@/capabilities/drama'
export type Settings = DramaWorkSettings
export type Context = DramaEpisodeContext
export type Selection = DramaEpisodeSelection
export type Scope = DramaConfirmScope
export type Summary = { planned: number; items: number; outcomes: number; errors: number }
/**
 * drama 域纯值类型（DTO / 端口载荷）。
 *
 * 纪律：本文件不 import React / services / 兄弟层；字段是后端快照在前端的投影，
 * 后端协议为唯一真源，前端不另存本地配置副本（AGENTS §7.4）。
 *
 * 层级：项目 → 剧集 → 剧情段 → 镜头（recon 02 §2.3）。本批为后端未接入前的外壳，
 * 只投影列表 / 剧集 / 设定 / 收件箱 / 队列所需的最小形状。
 */

/** 项目状态：全部 / 制作中 / 已暂停 / 已完成 / 未开始 / 需要处理。 */
export type DramaProjectStatus = 'draft' | 'running' | 'paused' | 'completed'

/** 剧集四段进度点：剧本 → 提示词 → 视频 → 成片。 */
export type StageKey = 'script' | 'prompt' | 'confirm' | 'video' | 'render' | 'done'

/** 单段进度点色调：未开始 / 进行中 / 已完成 / 待审阅 / 错误 / 就绪。 */
export type StageTone = 'idle' | 'active' | 'done' | 'review' | 'error' | 'ready'

/** 中性语义色（与视图层 Tag tone 对齐；model 不引用 shared/ui，映射在视图层完成）。 */
export type DramaTone = 'default' | 'success' | 'warning' | 'danger' | 'info'

/** 项目卡片摘要（列表 / 详情头部共用）。 */
export interface DramaProject {
  id: string
  title: string
  status: DramaProjectStatus
  ratio: string
  style: string
  updatedAt: number
  revision?: number
  settings?: Settings
  chapters?: DramaChapterSummary[]
  episodes?: DramaEpisode[]
  doneEpisodes?: number
  totalEpisodes?: number
  /** 剧照缩略图 resourceId 投影；空数组由封面占位兜底。 */
  thumbnails: string[]
  /** 草稿态：回到创建页续编，不入制作队列。 */
  draft: boolean
}

/** 剧集摘要：四段进度点 + 成片 / 镜头统计。 */
export interface DramaEpisode {
  id: string
  number: number
  title: string
  stages: Record<StageKey, StageTone>
  finalCount: number
  totalShots: number
}

/** 设定条目分组：角色 / 道具 / 场景 / 造型 / 音色。 */
export type CastKind = 'character' | 'prop' | 'scene' | 'look'

export interface CastItem {
  id: string
  kind: CastKind
  label: string
  locked: boolean
  referenceId: string | null
}

/** 待处理收件箱分级：媒体就绪 / 待审阅 / 集错误 / 已暂停 / 选角失败 / 段失败。 */
export type InboxKind =
  'mediaReady' | 'review' | 'error' | 'paused' | 'castingFailed' | 'segmentFailed'

export interface InboxItem {
  id: string
  kind: InboxKind
  episodeId: string
  message: string
}

export type QueueStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled'

export interface QueueItem {
  id: string
  episodeId: string
  label: string
  status: QueueStatus
}

/** 原始素材格式：小说原文 / 剧本 / 分镜。 */
export type SourceFormat = 'novel' | 'script' | 'storyboard'
/** 分集方式：按章分集 / 整本自动分集。 */
export type SplitMode = 'byChapter' | 'whole'
export type Ratio = '9:16' | '16:9' | '1:1'
/** 审阅方式：先出样片 / 每集确认提示词 / 全自动。 */
export type ReviewMode = 'sample' | 'promptPerEpisode' | 'automatic'
/** 生成节奏：顺序 / 并行。 */
export type Rhythm = 'sequential' | 'parallel'
/** 段落衔接：尾帧续接 / 并行。 */
export type Continuity = 'lastFrame' | 'parallel'

/** 新建项目表单草稿（本地形状，不直接落库；提交快照经端口压成 DTO）。 */
export interface DramaDraft {
  title: string
  sourceFormat: SourceFormat
  sourceText: string
  splitMode: SplitMode
  chaptersPerEpisode: number
  selectedChapterIds: string[]
  ratio: Ratio
  episodeDuration: number
  dialogueLanguage: string
  rhythm: Rhythm
  continuity: Continuity
  modelId: string | null
  budgetCap: number | null
  reviewMode: ReviewMode
}

/** 报价预估：known=false 表示报价暂不可用（B-03 模型单价 / 能力矩阵未接）。 */
export interface DramaQuote {
  known: boolean
  episodeCount: number | null
  creditsMin: number | null
  creditsMax: number | null
}

/** 模型目录候选（logicalmodel/provider 能力探测，B-03 未接入前为空）。 */
export interface ModelOption {
  id: string
  label: string
}

/** 转画布交接定位 DTO（B-01/B-07/B-08 未接入前返回 null）。 */
export interface DramaCanvasFocus {
  projectId: string
  episodeId: string | null
  segmentId: string | null
}

/** 项目状态运行期清单（筛选徽标顺序用；与 DramaProjectStatus 声明同源）。 */
export const PROJECT_STATUSES = ['running', 'paused', 'completed', 'draft'] as const

/** 画幅可选档（老项目 9:16 / 16:9 / 1:1）。 */
export const RATIO_OPTIONS: readonly Ratio[] = ['9:16', '16:9', '1:1']

/** 四段进度点顺序（剧本 → 提示词 → 视频 → 成片）。 */
export const STAGE_KEYS: readonly StageKey[] = [
  'script',
  'prompt',
  'confirm',
  'video',
  'render',
  'done',
]

/** 设定面板分组顺序。 */
export const CAST_KINDS: readonly CastKind[] = ['character', 'prop', 'scene', 'look']
