import type {
  WorkbenchBatchItem,
  WorkbenchCategory,
  WorkbenchDraft,
  WorkbenchFailure,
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
 * 本域声明的端口（纯类型），由 `app/` 装配层按轴注入。
 *
 * 纪律（§7.12）：一条能力轴一个端口接口；不设整域聚合依赖袋，不用整域 `available`
 * 布尔表达可用性——某轴端口缺省即该轴不可用，页面渲染外壳 / disabled 占位 / 缺口文案，
 * 不造本地假成功链路。端口参数与返回值只收本域自有类型。
 *
 * IO 名册：fetch / localStorage / sessionStorage / localforage / crypto.randomUUID /
 * EventSource 一律不出现在 `features/**`，只能经这些端口注入（守卫 G4）。
 * 端口请求带账号语义：账号切换后旧结果由消费方丢弃（session scope）。
 */

/** 目录读轴：场景分类、场景卡片、模型、规格、提示词预设。 */
export interface WorkbenchCatalogPort {
  listCategories(signal?: AbortSignal): Promise<WorkbenchCategory[]>
  listScenes(signal?: AbortSignal): Promise<WorkbenchScene[]>
  listModels(kind: WorkbenchKind, signal?: AbortSignal): Promise<WorkbenchModelOption[]>
  listSpecs(kind: WorkbenchKind, signal?: AbortSignal): Promise<WorkbenchSpecOption[]>
  listPresets(kind: WorkbenchKind, signal?: AbortSignal): Promise<WorkbenchPromptPreset[]>
}

/** 素材选择轴：从素材库挑选引用（assets 门面边；由 app 注入适配器）。 */
export interface WorkbenchAssetsPort {
  pickRefs(
    kind: WorkbenchKind,
    slotKind: WorkbenchSlotKind,
    current: WorkbenchSlotRef[],
    signal?: AbortSignal,
  ): Promise<WorkbenchSlotRef[]>
}

/** 无返回值写动作结果（重试 / 取消 / 下载 / 跨域导航）。 */
export type WorkbenchActionOutcome =
  | { ok: true }
  | { ok: false; failure: WorkbenchFailure }

/** 提交生成结果。 */
export type WorkbenchSubmitOutcome =
  | { ok: true; batch: WorkbenchBatchItem }
  | { ok: false; failure: WorkbenchFailure }

/** 产物转参考图结果。 */
export type WorkbenchReferenceOutcome =
  | { ok: true; ref: WorkbenchSlotRef }
  | { ok: false; failure: WorkbenchFailure }

/** 生成提交与批次轴：submit / listBatches / retry / cancel（B-04：task 能力包未建，先占位）。 */
export interface WorkbenchGenerationPort {
  submit(draft: WorkbenchDraft, signal?: AbortSignal): Promise<WorkbenchSubmitOutcome>
  listBatches(signal?: AbortSignal): Promise<WorkbenchBatchItem[]>
  retry(batchId: string, signal?: AbortSignal): Promise<WorkbenchActionOutcome>
  cancel(batchId: string, signal?: AbortSignal): Promise<WorkbenchActionOutcome>
}

/** 积分报价轴（B-03：模型能力目录缺，先占位；未接入时返回未知占位报价）。 */
export interface WorkbenchQuotePort {
  quote(draft: WorkbenchDraft, signal?: AbortSignal): Promise<WorkbenchQuote>
}

/** 产物操作轴：产物下载等输出动作（不混入生成提交轴）。 */
export interface WorkbenchOutputPort {
  downloadOutput(output: WorkbenchOutput, signal?: AbortSignal): Promise<WorkbenchActionOutcome>
}

/** 产物转参考图轴：把产物交接回参考槽（独立素材引用动作，不混在生成端口）。 */
export interface WorkbenchReferencePort {
  useAsReference(output: WorkbenchOutput, signal?: AbortSignal): Promise<WorkbenchReferenceOutcome>
}

/**
 * 跨域动作 / 导航轴：他域生成或跳转回调（如做成视频）。
 * 由 app 装配注入；feature 内不得直接读路由、`window.location` 或调用他域实现。
 */
export interface WorkbenchNavigationPort {
  makeVideo(output: WorkbenchOutput, signal?: AbortSignal): Promise<WorkbenchActionOutcome>
}
