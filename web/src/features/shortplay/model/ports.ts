import type {
  AssetSummary,
  LanguageOption,
  ModelChoice,
  ModelSlotOption,
  ReferenceSchemeOption,
  ShortplayDetail,
  ShortplayDraft,
  ShortplayProject,
  ShortplaySettings,
  StyleOption,
} from './types'

/**
 * 本域声明的端口（纯类型），由 `app/` 装配层注入。
 *
 * IO 名册：fetch / localStorage / sessionStorage / localforage / crypto.randomUUID /
 * EventSource 一律不出现在 `features/**`，只能经这些端口注入（守卫 G4）。
 * 端口请求带账号语义：账号切换后旧结果由消费方丢弃（session scope）。
 *
 * 后端缺口：作品 / 分集 / 资产 / 设置读模型（B-06）、模型目录（B-03）、
 * 提取与出图出音任务（B-04）、精修画布联动（B-01 / B-07 / B-08）均未建；
 * 缺省回退只返回明确的未接入 / 空 / 不可用结果，不造成功假数据。
 */

/** 作品容器：列表 / 详情 / 建档 / 删除。 */
export interface ShortplayProjectPort {
  listProjects(signal?: AbortSignal): Promise<ShortplayProject[]>
  getProject(projectId: string, signal?: AbortSignal): Promise<ShortplayDetail>
  createProject(draft: ShortplayDraft, signal?: AbortSignal): Promise<ShortplayProject>
  deleteProject(projectId: string, signal?: AbortSignal): Promise<void>
}

/** 资产与提取：列表 / 提取入队 / 出图 / 出音 / 重试 / 锁定。 */
export interface ShortplayAssetPort {
  listAssets(projectId: string, signal?: AbortSignal): Promise<AssetSummary[]>
  extractAssets(projectId: string, signal?: AbortSignal): Promise<void>
  requestImage(assetId: string, signal?: AbortSignal): Promise<void>
  requestAudio(assetId: string, signal?: AbortSignal): Promise<void>
  retryAsset(assetId: string, signal?: AbortSignal): Promise<void>
  setLocked(assetId: string, locked: boolean, signal?: AbortSignal): Promise<void>
}

/** 设置读写：整份保存，回执为权威。 */
export interface ShortplaySettingsPort {
  getSettings(projectId: string, signal?: AbortSignal): Promise<ShortplaySettings>
  saveSettings(
    projectId: string,
    settings: ShortplaySettings,
    signal?: AbortSignal,
  ): Promise<ShortplaySettings>
}

/** 目录词表：风格 / 语言 / 参考方案 / 模型槽位（目录归后端，本域只消费）。 */
export interface ShortplayVocabPort {
  listStyles(signal?: AbortSignal): Promise<StyleOption[]>
  listLanguages(signal?: AbortSignal): Promise<LanguageOption[]>
  listReferenceSchemes(signal?: AbortSignal): Promise<ReferenceSchemeOption[]>
  listModelSlots(signal?: AbortSignal): Promise<ModelSlotOption[]>
}

/** 集画布按需创建 + 反查（B-01 / B-08：联动待后端就绪，先留 DTO 形状）。 */
export interface ShortplayCanvasPort {
  ensureEpisodeCanvas(
    projectId: string,
    episodeId: string,
    signal?: AbortSignal,
  ): Promise<{ canvasId: string }>
}

/** 本域完整端口集；`available=false` 时页面渲染外壳 + disabled 占位 + 缺口文案。 */
export interface ShortplayPorts {
  available: boolean
  accountScope: string
  projects: ShortplayProjectPort
  assets: ShortplayAssetPort
  settings: ShortplaySettingsPort
  vocab: ShortplayVocabPort
  canvas: ShortplayCanvasPort
}

/** 模型槽归一选择（设置面板回写形状，供端口 / hook 复用）。 */
export type { ModelChoice }
