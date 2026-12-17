import type {
  EcommerceClarityOption,
  EcommerceCreativeOption,
  EcommerceDraft,
  EcommerceDirection,
  EcommerceLanguageOption,
  EcommerceModelOption,
  EcommercePlatformOption,
  EcommerceProjectSummary,
  EcommercePhraseOption,
  EcommerceQuote,
  EcommerceRatioOption,
  EcommerceReferenceRef,
  EcommerceReferenceRole,
  EcommerceRegionOption,
  EcommerceRound,
  EcommerceSceneOption,
} from './types'

/**
 * 本域声明的端口（纯类型），由 `app/` 装配层注入。
 *
 * IO 名册：fetch / localStorage / sessionStorage / localforage / crypto.randomUUID /
 * EventSource 一律不出现在 `features/**`，只能经这些端口注入（守卫 G4）。
 * 端口请求带账号语义：账号切换后旧结果由消费方丢弃（session scope）。
 *
 * 后端缺口：项目 CRUD / 草稿 / 轮次（B-06）、方向推荐与策划提交（B-03/B-04/B-06）、
 * 模型目录与报价（B-03）、技能 prompt（B-05）、生成进度与产物回填（B-04/B-08）。
 * 缺省回退只返回明确的未接入 / 空 / 不可用结果，不造成功假数据。
 */

/** 目录读：场景 / 平台 / 语言 / 地区 / 模型 / 比例 / 创意选项。 */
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
  ): Promise<EcommerceReferenceRef[]>
}

/** 项目 / 草稿 / 方向 / 生成 / 交付产物操作（B-04/B-05/B-06/B-08，先占位）。 */
export interface EcommerceGenerationPort {
  submit(draft: EcommerceDraft, signal?: AbortSignal): Promise<EcommerceRound>
  listRounds(signal?: AbortSignal): Promise<EcommerceRound[]>
  retry(roundId: string, signal?: AbortSignal): Promise<EcommerceRound>
  cancel(roundId: string, signal?: AbortSignal): Promise<void>
  listDirections(signal?: AbortSignal): Promise<EcommerceDirection[]>
  selectDirection(directionId: string, signal?: AbortSignal): Promise<void>
  listProjects(signal?: AbortSignal): Promise<EcommerceProjectSummary[]>
  loadProject(projectId: string, signal?: AbortSignal): Promise<EcommerceDraft>
  saveDraft(draft: EcommerceDraft, signal?: AbortSignal): Promise<void>
  deleteProject(projectId: string, signal?: AbortSignal): Promise<void>
  downloadZip(roundId: string, signal?: AbortSignal): Promise<void>
  downloadLongImage(roundId: string, signal?: AbortSignal): Promise<void>
  /** 跳转到商品视频工作台（跨域导航由 app 注入适配器）。 */
  openVideoWorkbench(roundId: string, signal?: AbortSignal): Promise<void>
  /** 打开资产库（跨域导航由 app 注入适配器）。 */
  openAssetLibrary(signal?: AbortSignal): Promise<void>
}

/** 积分报价（B-03：模型能力目录缺，先占位）。 */
export interface EcommerceQuotePort {
  quote(draft: EcommerceDraft, signal?: AbortSignal): Promise<EcommerceQuote>
}

/** 本域完整端口集；`available=false` 时页面渲染外壳 + disabled 占位 + 缺口文案。 */
export interface EcommercePorts {
  available: boolean
  accountScope: string
  catalog: EcommerceCatalogPort
  assets: EcommerceAssetPort
  generation: EcommerceGenerationPort
  quote: EcommerceQuotePort
}
