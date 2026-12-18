/**
 * workbench 域纯值类型（无 React / IO / 兄弟层依赖）。
 *
 * 单页双壳：`kind=image|video` 复用同一套表单与画廊形状。
 * 跨域引用只经本域自持的窄 DTO（`WorkbenchSlotRef`），不深层 import assets 域；
 * 真实素材选择由 `app/` 经端口注入（见 model/ports.ts）。
 */

export type WorkbenchKind = 'image' | 'video'

export type WorkbenchSlotKind = 'firstFrame' | 'lastFrame' | 'reference'

/** 归一引用：resourceId 为唯一标识，version 为钉住的版本（null = 未钉版本）。 */
export interface WorkbenchSlotRef {
  resourceId: string
  version: number | null
  label: string
}

export interface WorkbenchSlot {
  kind: WorkbenchSlotKind
  required: boolean
  refs: WorkbenchSlotRef[]
}

export interface WorkbenchScene {
  id: string
  title: string
  categoryId: string
  description: string
}

export interface WorkbenchCategory {
  id: string
  title: string
}

export interface WorkbenchModelOption {
  id: string
  label: string
  kind: WorkbenchKind
}

export interface WorkbenchSpecOption {
  id: string
  label: string
  kind: WorkbenchKind
}

export interface WorkbenchPromptPreset {
  id: string
  title: string
  category: string
}

export type WorkbenchBatchStatus = 'queued' | 'running' | 'succeeded' | 'cancelled' | 'failed'

export interface WorkbenchOutput {
  id: string
  resourceId: string
  version: number | null
  thumbnailUrl: string | null
  status: WorkbenchBatchStatus
}

export interface WorkbenchBatchItem {
  id: string
  status: WorkbenchBatchStatus
  createdAt: number
  prompt: string
  modelId: string
  specId: string
  count: number
  outputs: WorkbenchOutput[]
}

/** 报价读模型：known=false 表示报价暂不可用（B-03：模型能力目录未接）。 */
export interface WorkbenchQuote {
  known: boolean
  credits: number | null
}

/**
 * 写操作失败原因分类：
 * - `unavailable`：该轴端口未接入（缺省占位，不造假成功链路）；
 * - `validation`：提交内容不合法；
 * - `conflict`：状态冲突（需刷新后重试）；
 * - `not_found`：记录不存在或已被删除；
 * - `unknown`：其余业务 / 链路失败。
 */
export type WorkbenchFailureReason =
  | 'unavailable'
  | 'validation'
  | 'conflict'
  | 'not_found'
  | 'unknown'

/** 分类化写失败：机器可读 reason，原始错误文案可选；展示文案归 messages。 */
export interface WorkbenchFailure {
  reason: WorkbenchFailureReason
  message: string | null
}

/** 提交前的表单草稿（本地形状，不直接落库）。 */
export interface WorkbenchDraft {
  kind: WorkbenchKind
  sceneId: string | null
  prompt: string
  slots: WorkbenchSlot[]
  modelId: string | null
  specId: string | null
  count: number
  audio: boolean
  watermark: boolean
}

/** 槽位定义（顺序即表单口径）：首帧 / 尾帧唯一，参考槽可多选。 */
export const SLOT_DEFINITIONS: readonly Readonly<{
  kind: WorkbenchSlotKind
  required: boolean
}>[] = [
  { kind: 'firstFrame', required: false },
  { kind: 'lastFrame', required: false },
  { kind: 'reference', required: false },
]

/** 各壳单次生成数量上限（观测口径：图片宫格 12、视频 8）。 */
export const MAX_COUNT: Record<WorkbenchKind, number> = {
  image: 12,
  video: 8,
}

/** 数量 stepper 可选档（老项目四格步进；超出上限由 model 规则夹取）。 */
export const STEPPER_OPTIONS: readonly number[] = [1, 2, 3, 4]

/** 画面描述字数上限：图片 32000、视频 8000。 */
export const PROMPT_LIMIT: Record<WorkbenchKind, number> = {
  image: 32000,
  video: 8000,
}
