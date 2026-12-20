/**
 * policysettings 能力包对外合同（与后端 `capability/policysettings` HTTP 面逐条对齐）。
 *
 * 对齐口径（以后端源码为准，不凭想象改 wire）：
 * - GET `/admin/settings?key=...` 响应：`{key, value, updated_by, created_at, updated_at, revision}`，
 *   `value` 为原始 JSON（后端 `json.RawMessage`），本包不解码成具名结构；
 * - PUT `/admin/settings/{key}?expected_revision=N` 请求体即原始 JSON 值，响应
 *   `{status:"stored", key, revision}`；
 * - 错误体为 `{"code":"policysettings.xxx","message":"..."}`；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`。
 *
 * 本文件只放纯类型 + 错误分类常量，不含 IO / 浏览器 API。
 */

// ---------------------------------------------------------------------------
// 响应 DTO（wire 形状，字段名与后端 handler 写出的键一致）
// ---------------------------------------------------------------------------

/** 一条系统设置行；`value` 保留原始 JSON 结构，由消费方按自身形状解码。 */
export interface PolicySetting {
  key: string
  /** 原始 JSON 值（对象 / 数组 / 标量 / null）；缺失时为 undefined。 */
  value: unknown
  updatedBy: string
  createdAt: string
  updatedAt: string
  /** 乐观并发令牌；首次写入从 1 起，每次成功 Set 递增。 */
  revision: number
}

/** PUT 成功回执（后端 `{status:"stored", key, revision}`）。 */
export interface PolicySettingStored {
  key: string
  revision: number
}

/**
 * 公开外观投影（DTO，前端 camelCase）。
 *
 * 后端 `PublicAppearance` wire 为 snake_case（`brand_name` / `login_video` …），
 * 适配器在边界做形状翻译；本包内部与消费方一律收 camelCase。空串表示“未配置”，
 * 消费方不得据此伪造品牌名 / 媒体地址。
 */
export interface PublicAppearance {
  brandName: string
  brandSlug: string
  loginTitle: string
  loginDescription: string
  logoLight: string
  logoDark: string
  loginVideo: string
  loginPoster: string
  loginAutoplay: boolean
  seoTitle: string
  seoDescription: string
  seoKeywords: string
  footerCopyright: string
  icpEnabled: boolean
  icpNumber: string
  purchaseLink: string
}

/** 公开特性开关投影（与后端 `policy.PublicFeatures` 字段一一对应）。 */
export interface PublicFeatures {
  welcomeEnabled: boolean
  creditsEnabled: boolean
  customChannelsEnabled: boolean
  frontendModelsEnabled: boolean
  taskCenterEnabled: boolean
  pluginCenterEnabled: boolean
  systemPluginsVisibleToUsers: boolean
  inspirationSourcesVisible: boolean
  timelineTranscriptionEnabled: boolean
  shortDramaEnabled: boolean
  shortplayEnabled: boolean
  imageWorkbenchEnabled: boolean
  videoWorkbenchEnabled: boolean
  ecommerceEnabled: boolean
  ecommerceVideoEnabled: boolean
}

/** `/features` 投影：`configured` 表示后端是否落过配置；开关集合缺失时全 false。 */
export interface FeaturesProjection {
  configured: boolean
  features: PublicFeatures
}

// ---------------------------------------------------------------------------
// 画布默认引擎（`drawing_engine` 公开读轴）
// ---------------------------------------------------------------------------

/** 受支持的画布编辑器引擎枚举；与后端 `policy.Engine*` 常量对齐。 */
export const DRAWING_ENGINES = ['excalidraw', 'tldraw'] as const

export type DrawingEngine = (typeof DRAWING_ENGINES)[number]

/** fail-closed 默认引擎：缺行 / 坏值 / 未知值一律回退 excalidraw。 */
export const DEFAULT_DRAWING_ENGINE: DrawingEngine = 'excalidraw'

/** 归一化 wire 上的引擎字符串；非枚举值回退默认引擎。 */
export function normalizeDrawingEngine(value: unknown): DrawingEngine {
  return DRAWING_ENGINES.includes(value as DrawingEngine) ? (value as DrawingEngine) : DEFAULT_DRAWING_ENGINE
}

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

/**
 * 分类化失败的机器可读 kind。与后端 `surface/http/handler.go:classify` 映射一一对应：
 *
 * | 后端 sentinel | HTTP | wire code | kind |
 * | --- | --- | --- | --- |
 * | ErrMissingKey | 404 | policysettings.missing | not_found |
 * | ErrInvalidKey | 400 | policysettings.key | invalid |
 * | ErrUnknownKey | 400 | policysettings.unknown_key | invalid |
 * | ErrInvalidValue | 400 | policysettings.value | invalid |
 * | ErrInvalidActor | 400 | policysettings.actor | invalid |
 * | ErrRevisionConflict | 409 | policysettings.conflict | conflict |
 * | ErrStoreUnavailable | 503 | policysettings.unavailable | unavailable |
 * | 鉴权拒绝 | 403 | policysettings.forbidden | forbidden |
 * | 方法不允许 | 405 | policysettings.method | method |
 *
 * 另有网络失败 / 取消 / 未知兜底：`network` / `aborted` / `unknown`。
 */
export type PolicySettingsErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'unavailable'
  | 'method'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface PolicySettingsError {
  kind: PolicySettingsErrorCode
  status: number
  /** 后端原始 wire code（如 `policysettings.conflict`）；网络失败时为空串。 */
  code: string
  message: string
}
