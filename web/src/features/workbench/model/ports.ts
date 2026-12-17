import type {
  WorkbenchBatchItem,
  WorkbenchCategory,
  WorkbenchDraft,
  WorkbenchKind,
  WorkbenchModelOption,
  WorkbenchOutput,
  WorkbenchPromptPreset,
  WorkbenchQuote,
  WorkbenchScene,
  WorkbenchSpecOption,
  WorkbenchSlotKind,
  WorkbenchSlotRef,
} from './types'

/**
 * 本域声明的端口（纯类型），由 `app/` 装配层注入。
 *
 * IO 名册：fetch / localStorage / sessionStorage / localforage / crypto.randomUUID /
 * EventSource 一律不出现在 `features/**`，只能经这些端口注入（守卫 G4）。
 * 端口请求带账号语义：账号切换后旧结果由消费方丢弃（session scope）。
 *
 * 后端缺口：模型目录 / 规格 / 提交生成 / 批次列表 / 素材解析均未建（B-03 / B-04 / B-06），
 * 缺省回退只返回明确的未接入 / 空 / 不可用结果，不造成功假数据。
 */

/** 目录读：场景分类、场景卡片、模型、规格、提示词预设。 */
export interface WorkbenchCatalogPort {
  listCategories(signal?: AbortSignal): Promise<WorkbenchCategory[]>
  listScenes(signal?: AbortSignal): Promise<WorkbenchScene[]>
  listModels(kind: WorkbenchKind, signal?: AbortSignal): Promise<WorkbenchModelOption[]>
  listSpecs(kind: WorkbenchKind, signal?: AbortSignal): Promise<WorkbenchSpecOption[]>
  listPresets(kind: WorkbenchKind, signal?: AbortSignal): Promise<WorkbenchPromptPreset[]>
}

/** 素材选择：从素材库挑选引用（assets 门面边；由 app 注入适配器）。 */
export interface WorkbenchAssetPort {
  pickRefs(
    kind: WorkbenchKind,
    slotKind: WorkbenchSlotKind,
    current: WorkbenchSlotRef[],
    signal?: AbortSignal,
  ): Promise<WorkbenchSlotRef[]>
}

/** 提交生成 / 批次查询 / 产物操作（B-04：task 能力包未建，先占位）。 */
export interface WorkbenchGenerationPort {
  submit(draft: WorkbenchDraft, signal?: AbortSignal): Promise<WorkbenchBatchItem>
  listBatches(signal?: AbortSignal): Promise<WorkbenchBatchItem[]>
  retry(batchId: string, signal?: AbortSignal): Promise<WorkbenchBatchItem>
  cancel(batchId: string, signal?: AbortSignal): Promise<void>
  downloadOutput(output: WorkbenchOutput, signal?: AbortSignal): Promise<void>
  useAsReference(output: WorkbenchOutput, signal?: AbortSignal): Promise<WorkbenchSlotRef>
  makeVideo(output: WorkbenchOutput, signal?: AbortSignal): Promise<void>
}

/** 积分报价（B-03：模型能力目录缺，先占位）。 */
export interface WorkbenchQuotePort {
  quote(draft: WorkbenchDraft, signal?: AbortSignal): Promise<WorkbenchQuote>
}

/** 本域完整端口集；`available=false` 时页面渲染外壳 + disabled 占位 + 缺口文案。 */
export interface WorkbenchPorts {
  available: boolean
  accountScope: string
  catalog: WorkbenchCatalogPort
  assets: WorkbenchAssetPort
  generation: WorkbenchGenerationPort
  quote: WorkbenchQuotePort
}
