/**
 * shortplay 域纯值类型（无 React / IO / 兄弟层依赖）。
 *
 * 两层模型：作品 → 集（原文切片）。集画布按需要建，无 stage / segment / take 状态机；
 * 与 drama（四层树）是两独立域，不共享业务规则，也不互 import 内部层。
 * 跨域引用只经本域自持的窄 DTO；真实 IO 由 `app/` 经端口注入（见 model/ports.ts）。
 */

/** 画幅五档（老项目 9:16 / 16:9 / 1:1 / 3:4 / 4:3）。 */
export type AspectRatio = '9:16' | '16:9' | '1:1' | '3:4' | '4:3'

/** 资产分组：角色 / 道具 / 场景。 */
export type AssetKind = 'character' | 'prop' | 'scene'

/** 提取 / 出图 / 出音任务状态（对齐老项目 job 状态色）。 */
export type AssetJobStatus = 'queued' | 'running' | 'succeeded' | 'cancelled' | 'failed'

/** 风格 / 语言 / 参考方案目录选项（目录由后端端口提供，未接入时为空）。 */
export interface StyleOption {
  id: string
  label: string
}

export interface LanguageOption {
  id: string
  label: string
}

export interface ReferenceSchemeOption {
  id: string
  label: string
}

/** 模型槽位选项（7 槽；模型目录待 B-03 接入）。 */
export interface ModelSlotOption {
  slotId: string
  label: string
  modelId: string | null
  modelLabel: string | null
}

/** 新建页单集草稿（本地形状，不直接落库）。 */
export interface EpisodeDraft {
  id: string
  title: string
  scriptText: string
}

/** 详情分集摘要：集号 / 标题 / 字数 / 原文预览 / 资产绑定 / 按需建的画布。 */
export interface EpisodeSummary {
  id: string
  number: number
  title: string
  wordCount: number
  scriptText: string
  assetIds: string[]
  canvasId: string | null
}

/** 资产摘要：分组 / 锁定 / 任务状态 / 缩略图 / 衍生造型。 */
export interface AssetSummary {
  id: string
  kind: AssetKind
  label: string
  locked: boolean
  status: AssetJobStatus
  thumbnailUrl: string | null
  assetIds: string[]
}

/** 单模型槽归一选择。 */
export interface ModelChoice {
  slotId: string
  modelId: string | null
  modelLabel: string | null
}

/** 详情页标签：分集 / 资产与提取 / 设置。 */
export type DetailTab = 'episodes' | 'assets' | 'settings'

/** 作品设置：画幅只读；风格 / 语言 / 参考方案 / 7 模型槽。 */
export interface ShortplaySettings {
  aspectRatio: AspectRatio
  styleId: string | null
  languageId: string | null
  referenceSchemeId: string | null
  modelSlots: ModelChoice[]
}

/** 作品容器行（列表卡片读模型）。 */
export interface ShortplayProject {
  id: string
  name: string
  aspectRatio: AspectRatio
  episodeCount: number
  createdAt: number
  updatedAt: number
}

/** 详情读模型：作品 + 分集 + 资产 + 设置。 */
export interface ShortplayDetail {
  project: ShortplayProject
  episodes: EpisodeSummary[]
  assets: AssetSummary[]
  settings: ShortplaySettings
}

/** 新建页表单草稿（本地形状，提交时由端口压成 DTO）。 */
export interface ShortplayDraft {
  name: string
  aspectRatio: AspectRatio
  styleId: string | null
  languageId: string | null
  episodes: EpisodeDraft[]
}

/** 画幅五档（顺序即表单口径）。 */
export const ASPECT_RATIO_VALUES: readonly AspectRatio[] = [
  '9:16',
  '16:9',
  '1:1',
  '3:4',
  '4:3',
]

/** 单集原文字数上限（老项目 ≤12000 字，服务端只校验不分集）。 */
export const MAX_SCRIPT_CHARS = 12000

/** 模型槽位数量（老项目 7 槽）。 */
export const MODEL_SLOT_COUNT = 7

/** 模型槽位 id（顺序即设置面板口径）。 */
export const MODEL_SLOT_IDS: readonly string[] = [
  'slot-1',
  'slot-2',
  'slot-3',
  'slot-4',
  'slot-5',
  'slot-6',
  'slot-7',
]
