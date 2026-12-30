/**
 * policysettings 能力包对外合同（与后端 `capability/policysettings` HTTP 面逐条对齐）。
 *
 * 对齐口径（以后端源码为准，不凭想象改 wire）：
 * - wire DTO 由后端声明生成物提供，落点 `./generated/contracts.ts`（`// Code generated`
 *   标记，真源 `backend/capability/policysettings/api` DTO 与 `surface/http` 路由）；本文件以
 *   既有导出名转发 wire 别名，DTO 投影派生自 wire 别名，不再手写 wire 字段清单；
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
// wire DTO（转发自生成物；字段名与后端 Go json tag 一致）
// ---------------------------------------------------------------------------

import type {
  AppearanceUpdateAnnouncement as AppearanceUpdatesWireGen,
  AppearanceUpdateBlock as AppearanceUpdateBlockWireGen,
  AppearanceUpdateRelease as AppearanceUpdateReleaseWireGen,
  MaskedPlatformStorageConfig as MaskedStorageWireGen,
  PlatformStorageConfigInput as StorageInputWireGen,
  PublicAppearance as PublicAppearanceWireGen,
  Setting as SettingWireGen,
} from './generated/contracts'
import {
  cdnAuthModes,
  drawingEngines,
  platformStorageDrivers,
  s3Presets,
} from './generated/vocab'

type SettingWire = SettingWireGen
type PublicAppearanceWire = PublicAppearanceWireGen
type PlatformStorageConfigInputWire = StorageInputWireGen
type MaskedPlatformStorageConfigWire = MaskedStorageWireGen

export type {
  SettingWire,
  PublicAppearanceWire,
  PlatformStorageConfigInputWire,
  MaskedPlatformStorageConfigWire,
}

// ---------------------------------------------------------------------------
// 响应 DTO（能力包 camelCase 投影；翻译由适配器在边界完成）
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

/** 版本更新块类型闭词表（服务端校验；wire 仍为普通字符串，不在生成物注册枚举组）。 */
export const APPEARANCE_UPDATE_BLOCK_TYPES = ['text', 'image', 'video'] as const
export type AppearanceUpdateBlockType = (typeof APPEARANCE_UPDATE_BLOCK_TYPES)[number]

/** 版本更新块布局闭词表（空值按 full 读侧回落）。 */
export const APPEARANCE_UPDATE_LAYOUTS = ['full', 'half'] as const
export type AppearanceUpdateLayout = (typeof APPEARANCE_UPDATE_LAYOUTS)[number]

/** 承载正文文本的块类型闭集；其余块类型（image / video）承载媒体 URL。 */
export const APPEARANCE_UPDATE_TEXT_TYPES: readonly AppearanceUpdateBlockType[] = ['text']

/**
 * 判断块类型是否承载正文文本；其余类型承载媒体 URL。
 * 口径与后端 `validateAppearanceUpdates`（module.go）一致，分类描述归能力包，前端不二次判断类型。
 */
export function isAppearanceTextBlockType(type: string): boolean {
  return (APPEARANCE_UPDATE_TEXT_TYPES as readonly string[]).includes(type)
}

/** 一条版本更新块（前端 camelCase 投影）。 */
export interface AppearanceUpdateBlock {
  id: string
  type: string
  text: string
  mediaUrl: string
  caption: string
  layout: string
}

/** 一个版本发布（前端 camelCase 投影；`blocks` 数组顺序即展示顺序）。 */
export interface AppearanceUpdateRelease {
  id: string
  version: string
  title: string
  date: string
  blocks: AppearanceUpdateBlock[]
}

/**
 * 站点外观内的版本更新公告子结构（前端 camelCase 投影）。
 *
 * 无已读标记 / 级别 / 置顶 / 发布时间戳；排序由 `releases` / `blocks` 数组顺序承载。
 * 未配置时 `enabled=false`、`currentVersion=''`、`releases=[]`。
 */
export interface AppearanceUpdates {
  enabled: boolean
  currentVersion: string
  releases: AppearanceUpdateRelease[]
}

/** 安全空更新公告：失败 / 缺行时 fail-closed 隐藏全部版本块。 */
export const EMPTY_APPEARANCE_UPDATES: AppearanceUpdates = {
  enabled: false,
  currentVersion: '',
  releases: [],
}

/**
 * 公开端可展示的发布条目：仅当公告开启时按 `releases` 数组顺序返回。
 * 不做已读 / 未读、置顶或级别排序；顺序即展示顺序。
 */
export function publicChangelogReleases(appearance: PublicAppearance): AppearanceUpdateRelease[] {
  return appearance.updates.enabled ? appearance.updates.releases : []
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
  updates: AppearanceUpdates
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
// 平台存储配置（B9b 管理面：masked 读 / CAS 保存 / 草稿自检）
// ---------------------------------------------------------------------------

/** 平台存储驱动枚举；取值来自后端生成物 `./generated/vocab.ts`（真源 `api/contract.go`）。 */
export const PLATFORM_STORAGE_DRIVERS = platformStorageDrivers
export type PlatformStorageDriver = (typeof platformStorageDrivers)[number]

/** CDN 鉴权模式枚举；取值来自后端生成物 `./generated/vocab.ts`（真源 `api/contract.go`）。 */
export const CDN_AUTH_MODES = cdnAuthModes
export type CdnAuthMode = (typeof cdnAuthModes)[number]

/** S3 兼容预设枚举；取值来自后端生成物 `./generated/vocab.ts`（真源 `api/contract.go`）。 */
export const S3_PRESETS = s3Presets
export type S3Preset = (typeof s3Presets)[number]

/**
 * 平台存储配置提交草稿（前端 camelCase；适配器在边界翻译成 wire snake_case）。
 * 凭证留空表示保留既有密封凭证；非空明文由后端注入的 codec 密封后落库。
 */
export interface PlatformStorageConfigInput {
  driver: string
  bucket: string
  endpoint: string
  region: string
  pathPrefix: string
  publicBaseURL: string
  cdnBaseURL: string
  cdnAuthMode: string
  requireCDN: boolean
  allowPrivateProxy: boolean
  pathStyle: boolean
  s3Preset: string
  accessKeyID: string
  accessKeySecret: string
  sessionToken: string
}

/**
 * 平台存储配置 masked 投影（管理面读轴，绝不回显 secret）。
 * `hasAccessKeySecret` / `hasSessionToken` 只表达是否已配置；`testedDigest` / `testedAt`
 * 为最近一次自检结论；`revision` 是 CAS 乐观并发令牌。
 */
export interface MaskedPlatformStorageConfig {
  driver: string
  bucket: string
  endpoint: string
  region: string
  pathPrefix: string
  publicBaseURL: string
  cdnBaseURL: string
  cdnAuthMode: string
  requireCDN: boolean
  allowPrivateProxy: boolean
  pathStyle: boolean
  s3Preset: string
  hasAccessKeySecret: boolean
  hasSessionToken: boolean
  testedDigest: string
  testedAt: string
  revision: number
  updatedBy: string
  updatedAt: string
}

/** 一次草稿自检结论（写 → 读回 → 删；结论不持久化，失败不覆盖既有 digest）。 */
export interface PlatformStorageProbeVerdict {
  /** 后端稳定判定：`ok` / `read_back_mismatch` / `skipped`；空串表示无结论。 */
  ok: boolean
  reason: string
  message: string
  digest: string
  bytes: number
  testedAt: string
}

// ---------------------------------------------------------------------------
// 画布默认引擎（`drawing_engine` 公开读轴）
// ---------------------------------------------------------------------------

/** 受支持的画布编辑器引擎枚举；取值来自后端生成物 `./generated/vocab.ts`（真源 `policy.Engine*`）。 */
export const DRAWING_ENGINES = drawingEngines

export type DrawingEngine = (typeof drawingEngines)[number]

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
