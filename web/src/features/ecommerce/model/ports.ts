import type {
  EcommerceClarityOption,
  EcommerceCreativeOption,
  EcommerceDraft,
  EcommerceDirection,
  EcommerceLanguageOption,
  EcommerceModelOption,
  EcommercePhraseOption,
  EcommercePlatformOption,
  EcommerceProjectSummary,
  EcommerceQuote,
  EcommerceRatioOption,
  EcommerceReferenceRef,
  EcommerceReferenceRole,
  EcommerceRegionOption,
  EcommerceRound,
  EcommerceSceneOption,
} from './types'

/**
 * 本域声明的端口（纯类型），由 `app/` 装配层按能力轴注入。
 *
 * IO 名册：fetch / localStorage / sessionStorage / localforage / crypto.randomUUID /
 * EventSource 一律不出现在 `features/**`，只能经这些端口注入（守卫 G4）。
 * 端口请求带账号语义：账号切换后旧结果由消费方丢弃（session scope）；账号作用域
 * 不作为端口轴打包，由页面 / hook 单独接收。
 *
 * 可用性按轴表达：端口缺省（undefined）即该轴未接入，页面渲染外壳 / disabled 占位 /
 * 缺口文案，不造成功假数据；不存在整域 `available` 依赖袋。
 *
 * 后端缺口：项目 CRUD / 草稿 / 轮次（B-06）、方向推荐与策划提交（B-03/B-04/B-06）、
 * 模型目录与报价（B-03）、技能 prompt（B-05）、生成进度与产物回填（B-04/B-08）。
 */

/** 写 / 动作失败分类（机器码；展示文案归 messages，key 前缀 `ecommerce.error.`）。 */
export type EcommerceFailureReason =
  /** 对应端口轴未接入（缺省不可用）。 */
  | 'unavailable'
  /** 请求参数 / 表单内容不合法。 */
  | 'validation'
  /** 并发 / 状态冲突。 */
  | 'conflict'
  /** 目标不存在或已被删除。 */
  | 'notFound'
  /** 其余未分类失败。 */
  | 'unknown'

export interface EcommerceFailure {
  reason: EcommerceFailureReason
  message?: string
}

/** 可分类结果：成功带值，失败带机器可读 reason；禁止用 `boolean` / `T | null` 表示写失败。 */
export type EcommerceResult<T> = { ok: true; value: T } | { ok: false; failure: EcommerceFailure }

/** 目录读：场景 / 平台 / 语言 / 地区 / 模型 / 比例 / 清晰度 / 创意选项 / 短语。 */
export interface EcommerceCatalogPort {
  listScenes(signal?: AbortSignal): Promise<EcommerceSceneOption[]>
  listPlatforms(signal?: AbortSignal): Promise<EcommercePlatformOption[]>
  listLanguages(signal?: AbortSignal): Promise<EcommerceLanguageOption[]>
  listRegions(signal?: AbortSignal): Promise<EcommerceRegionOption[]>
  listModels(signal?: AbortSignal): Promise<EcommerceModelOption[]>
  listRatios(signal?: AbortSignal): Promise<EcommerceRatioOption[]>
  listClarities(signal?: AbortSignal): Promise<EcommerceClarityOption[]>
  listCreativeOptions(signal?: AbortSignal): Promise<EcommerceCreativeOption[]>
  listPhrases(signal?: AbortSignal): Promise<EcommercePhraseOption[]>
}

/** 素材选择：从素材库挑选引用（assets 门面边；由 app 注入适配器）。 */
export interface EcommerceAssetPort {
  pickRefs(
    role: EcommerceReferenceRole,
    current: EcommerceReferenceRef[],
    signal?: AbortSignal,
  ): Promise<EcommerceResult<EcommerceReferenceRef[]>>
}

/** 生成与轮次：提交 / 轮次读 / 重试 / 取消 / 方向（B-04/B-05/B-06/B-08，先占位）。 */
export interface EcommerceGenerationPort {
  submit(draft: EcommerceDraft, signal?: AbortSignal): Promise<EcommerceResult<EcommerceRound>>
  listRounds(signal?: AbortSignal): Promise<EcommerceRound[]>
  retry(roundId: string, signal?: AbortSignal): Promise<EcommerceResult<EcommerceRound>>
  cancel(roundId: string, signal?: AbortSignal): Promise<EcommerceResult<void>>
  listDirections(signal?: AbortSignal): Promise<EcommerceDirection[]>
  selectDirection(directionId: string, signal?: AbortSignal): Promise<EcommerceResult<void>>
}

/** 项目 / 草稿：列表 / 载入 / 保存草稿 / 删除（B-06）。 */
export interface EcommerceProjectPort {
  listProjects(signal?: AbortSignal): Promise<EcommerceProjectSummary[]>
  loadProject(projectId: string, signal?: AbortSignal): Promise<EcommerceResult<EcommerceDraft>>
  saveDraft(draft: EcommerceDraft, signal?: AbortSignal): Promise<EcommerceResult<void>>
  deleteProject(projectId: string, signal?: AbortSignal): Promise<EcommerceResult<void>>
}

/** 积分报价（B-03：模型能力目录缺，先占位；known=false 即报价暂不可用）。 */
export interface EcommerceQuotePort {
  quote(draft: EcommerceDraft, signal?: AbortSignal): Promise<EcommerceQuote>
}

/** 交付产物动作：打包下载 / 长图拼接（不混入生成端口）。 */
export interface EcommerceDeliveryPort {
  downloadZip(roundId: string, signal?: AbortSignal): Promise<EcommerceResult<void>>
  downloadLongImage(roundId: string, signal?: AbortSignal): Promise<EcommerceResult<void>>
}

/** 跨域导航动作：独立于能力端口，由 app 注入回调 / 动作端口（与 `onNavigate` 同口径）。 */
export interface EcommerceNavigationPort {
  /** 跳转到商品视频工作台。 */
  openVideoWorkbench(roundId: string, signal?: AbortSignal): Promise<EcommerceResult<void>>
  /** 打开资产库。 */
  openAssetLibrary(signal?: AbortSignal): Promise<EcommerceResult<void>>
}
