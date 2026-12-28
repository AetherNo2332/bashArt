/**
 * policysettings 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/admin/settings` 端点，做 wire DTO ↔ 端口类型、错误分类翻译；
 * - 不在包内重写后端业务规则：不判权限、不校验取值形状、不造默认值；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import {
  normalizeDrawingEngine,
  type DrawingEngine,
  type FeaturesProjection,
  type MaskedPlatformStorageConfig,
  type MaskedPlatformStorageConfigWire,
  type PlatformStorageConfigInput,
  type PlatformStorageProbeVerdict,
  EMPTY_APPEARANCE_UPDATES,
  type AppearanceUpdateBlock,
  type AppearanceUpdateRelease,
  type AppearanceUpdates,
  type PolicySetting,
  type PolicySettingsError,
  type PolicySettingsErrorCode,
  type PolicySettingStored,
  type PublicAppearance,
  type PublicAppearanceWire,
  type PublicFeatures,
  type SettingWire,
} from './contracts'
import type {
  AppearanceUpdateAnnouncement as AppearanceUpdatesWireGen,
  AppearanceUpdateBlock as AppearanceUpdateBlockWireGen,
  AppearanceUpdateRelease as AppearanceUpdateReleaseWireGen,
} from './generated/contracts'
import type {
  PlatformStorageAdminPort,
  PolicySettingsAdminPort,
  PolicySettingsPublicPort,
} from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface PolicySettingsAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器即管理面轴 + 平台存储配置轴 + 公开读轴端口；app 可直接注入。 */
export type PolicySettingsAdapter = PolicySettingsAdminPort &
  PlatformStorageAdminPort &
  PolicySettingsPublicPort

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): PolicySettingsError {
  let kind: PolicySettingsErrorCode
  switch (code) {
    case 'policysettings.missing':
      kind = 'not_found'
      break
    case 'policysettings.key':
    case 'policysettings.unknown_key':
    case 'policysettings.value':
    case 'policysettings.actor':
      kind = 'invalid'
      break
    case 'policysettings.conflict':
      kind = 'conflict'
      break
    case 'policysettings.forbidden':
      kind = 'forbidden'
      break
    case 'policysettings.unavailable':
      kind = 'unavailable'
      break
    case 'policysettings.method':
      kind = 'method'
      break
    default:
      switch (status) {
        case 400:
          kind = 'invalid'
          break
        case 401:
          kind = 'unauthenticated'
          break
        case 403:
          kind = 'forbidden'
          break
        case 404:
          kind = 'not_found'
          break
        case 405:
          kind = 'method'
          break
        case 409:
          kind = 'conflict'
          break
        case 503:
          kind = 'unavailable'
          break
        default:
          kind = 'unknown'
      }
  }
  return { kind, status, code, message }
}

/** 已分类错误的类型守卫：适配器内 classify 抛出的错误原样保留。 */
function isPolicySettingsError(err: unknown): err is PolicySettingsError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as PolicySettingsError).kind === 'string' &&
    typeof (err as PolicySettingsError).status === 'number' &&
    typeof (err as PolicySettingsError).code === 'string'
  )
}

/** 把底层错误归一为分类化 PolicySettingsError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): PolicySettingsError {
  if (isPolicySettingsError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

/** 404 / `policysettings.missing` 视为“未设置”，由 `get` 归一为 null。 */
function isMissing(err: unknown): boolean {
  if (err instanceof HttpError) {
    return err.code === 'policysettings.missing' || err.status === 404
  }
  return false
}

function fromWire(wire: SettingWire): PolicySetting {
  return {
    key: wire.key,
    value: wire.value,
    updatedBy: wire.updated_by,
    createdAt: wire.created_at,
    updatedAt: wire.updated_at,
    revision: wire.revision,
  }
}

/** 安全空外观：失败 / 缺行时的 fail-closed 投影，不伪造品牌。 */
const EMPTY_APPEARANCE: PublicAppearance = {
  brandName: '',
  loginTitle: '',
  loginDescription: '',
  logoLight: '',
  logoDark: '',
  loginVideo: '',
  loginPoster: '',
  loginAutoplay: false,
  seoTitle: '',
  seoDescription: '',
  seoKeywords: '',
  footerCopyright: '',
  icpEnabled: false,
  icpNumber: '',
  purchaseLink: '',
  updates: { ...EMPTY_APPEARANCE_UPDATES, releases: [] },
}

/** 全部关闭的特性投影：失败 / 缺行时 fail-closed 隐藏入口。 */
const DISABLED_FEATURES: PublicFeatures = {
  welcomeEnabled: false,
  creditsEnabled: false,
  customChannelsEnabled: false,
  frontendModelsEnabled: false,
  taskCenterEnabled: false,
  pluginCenterEnabled: false,
  systemPluginsVisibleToUsers: false,
  inspirationSourcesVisible: false,
  timelineTranscriptionEnabled: false,
  shortDramaEnabled: false,
  imageWorkbenchEnabled: false,
  videoWorkbenchEnabled: false,
  ecommerceEnabled: false,
  ecommerceVideoEnabled: false,
}

/** 缺失 / 非布尔字段一律按 false：开关投影不得把缺省读成开启。 */
function boolFlag(value: unknown): boolean {
  return value === true
}

function blockFromWire(block: AppearanceUpdateBlockWireGen): AppearanceUpdateBlock {
  return {
    id: block.id ?? '',
    type: block.type ?? '',
    text: block.text ?? '',
    mediaUrl: block.media_url ?? '',
    caption: block.caption ?? '',
    layout: block.layout ?? '',
  }
}

function releaseFromWire(release: AppearanceUpdateReleaseWireGen): AppearanceUpdateRelease {
  return {
    id: release.id ?? '',
    version: release.version ?? '',
    title: release.title ?? '',
    date: release.date ?? '',
    blocks: (release.blocks ?? []).map(blockFromWire),
  }
}

/** 公开读侧更新公告投影；缺行 / 坏值按关闭态回落，不伪造发布。 */
function updatesFromWire(wire: AppearanceUpdatesWireGen | undefined): AppearanceUpdates {
  if (typeof wire !== 'object' || wire === null) return { ...EMPTY_APPEARANCE_UPDATES, releases: [] }
  return {
    enabled: wire.enabled === true,
    currentVersion: wire.current_version ?? '',
    releases: (wire.releases ?? []).map(releaseFromWire),
  }
}

function appearanceFromWire(wire: PublicAppearanceWire): PublicAppearance {
  return {
    brandName: wire.brand_name ?? '',
    loginTitle: wire.login_title ?? '',
    loginDescription: wire.login_description ?? '',
    logoLight: wire.logo_light ?? '',
    logoDark: wire.logo_dark ?? '',
    loginVideo: wire.login_video ?? '',
    loginPoster: wire.login_poster ?? '',
    loginAutoplay: wire.login_autoplay === true,
    seoTitle: wire.seo_title ?? '',
    seoDescription: wire.seo_description ?? '',
    seoKeywords: wire.seo_keywords ?? '',
    footerCopyright: wire.footer_copyright ?? '',
    icpEnabled: wire.icp_enabled === true,
    icpNumber: wire.icp_number ?? '',
    purchaseLink: wire.purchase_link ?? '',
    updates: updatesFromWire(wire.updates),
  }
}

/** 草稿自检结论 wire（后端 `probeVerdict`，本地封装未进生成物）。 */
interface ProbeVerdictWire {
  ok?: boolean
  reason?: string
  message?: string
  digest?: string
  bytes?: number
  tested_at?: string
}

interface FeaturesWire {
  configured?: boolean
  features?: Partial<Record<keyof PublicFeatures, unknown>>
}

function featuresFromWire(wire: FeaturesWire): FeaturesProjection {
  const source = wire.features ?? {}
  const features = { ...DISABLED_FEATURES }
  for (const key of Object.keys(features) as (keyof PublicFeatures)[]) {
    features[key] = boolFlag(source[key])
  }
  return { configured: wire.configured === true, features }
}

/** masked wire → 前端 camelCase 投影；缺行 / 缺字段按零值，不伪造凭证状态。 */
function maskedFromWire(wire: MaskedPlatformStorageConfigWire): MaskedPlatformStorageConfig {
  return {
    driver: wire.driver ?? '',
    bucket: wire.bucket ?? '',
    endpoint: wire.endpoint ?? '',
    region: wire.region ?? '',
    pathPrefix: wire.path_prefix ?? '',
    publicBaseURL: wire.public_base_url ?? '',
    cdnBaseURL: wire.cdn_base_url ?? '',
    cdnAuthMode: wire.cdn_auth_mode ?? '',
    requireCDN: wire.require_cdn === true,
    allowPrivateProxy: wire.allow_private_proxy === true,
    pathStyle: wire.path_style === true,
    s3Preset: wire.s3_preset ?? '',
    hasAccessKeySecret: wire.has_access_key_secret === true,
    hasSessionToken: wire.has_session_token === true,
    testedDigest: wire.tested_digest ?? '',
    testedAt: wire.tested_at ?? '',
    revision: typeof wire.revision === 'number' ? wire.revision : 0,
    updatedBy: wire.updated_by ?? '',
    updatedAt: wire.updated_at ?? '',
  }
}

/** 前端提交草稿 → wire snake_case；空字符串字段下行，布尔原样透传。 */
function inputToWire(input: PlatformStorageConfigInput): Record<string, unknown> {
  return {
    driver: input.driver,
    bucket: input.bucket,
    endpoint: input.endpoint,
    region: input.region,
    path_prefix: input.pathPrefix,
    public_base_url: input.publicBaseURL,
    cdn_base_url: input.cdnBaseURL,
    cdn_auth_mode: input.cdnAuthMode,
    require_cdn: input.requireCDN,
    allow_private_proxy: input.allowPrivateProxy,
    path_style: input.pathStyle,
    s3_preset: input.s3Preset,
    access_key_id: input.accessKeyID,
    access_key_secret: input.accessKeySecret,
    session_token: input.sessionToken,
  }
}

function verdictFromWire(wire: ProbeVerdictWire): PlatformStorageProbeVerdict {
  return {
    ok: wire.ok === true,
    reason: wire.reason ?? '',
    message: wire.message ?? '',
    digest: wire.digest ?? '',
    bytes: typeof wire.bytes === 'number' ? wire.bytes : 0,
    testedAt: wire.tested_at ?? '',
  }
}

export function createPolicySettingsAdapter(deps: PolicySettingsAdapterDeps): PolicySettingsAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  return {
    async get(key, signal) {
      const q = `?key=${encodeURIComponent(key)}`
      try {
        const body = await requestJson<SettingWire>(
          joinUrl(baseUrl, `/admin/settings${q}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        return fromWire(body)
      } catch (err) {
        if (isMissing(err)) return null
        throw normalize(err)
      }
    },

    async set(key, rawJSONValue, expectedRevision, signal) {
      const q =
        expectedRevision === undefined
          ? ''
          : `?expected_revision=${encodeURIComponent(String(expectedRevision))}`
      const body = await requestJson<PolicySettingStored>(
        joinUrl(baseUrl, `/admin/settings/${encodeURIComponent(key)}${q}`),
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          credentials: 'include',
          body: JSON.stringify(rawJSONValue),
          signal,
        },
        fetchImpl,
      )
      return { key: body.key, revision: body.revision }
    },

    async getPublicAppearance(signal) {
      try {
        const body = await requestJson<PublicAppearanceWire>(
          joinUrl(baseUrl, '/public/appearance'),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        return appearanceFromWire(body)
      } catch {
        // fail-closed：返回安全空外观，不抛错、不伪造品牌。
        return EMPTY_APPEARANCE
      }
    },

    async getFeatures(signal) {
      try {
        const body = await requestJson<FeaturesWire>(
          joinUrl(baseUrl, '/features'),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        return featuresFromWire(body)
      } catch {
        // fail-closed：configured=false + 全部关闭，隐藏入口。
        return { configured: false, features: { ...DISABLED_FEATURES } }
      }
    },

    async drawingEngine(signal) {
      try {
        const body = await requestJson<{ default_engine: string }>(
          joinUrl(baseUrl, '/public/drawing-engine'),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        return normalizeDrawingEngine(body.default_engine)
      } catch {
        // fail-closed：缺行 / 不可用 / 坏值回退 excalidraw，不猜测其它引擎。
        return normalizeDrawingEngine(null)
      }
    },

    async getConfig(signal) {
      try {
        const body = await requestJson<MaskedPlatformStorageConfigWire>(
          joinUrl(baseUrl, '/admin/settings/storage'),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        return maskedFromWire(body)
      } catch (err) {
        throw normalize(err)
      }
    },

    async saveConfig(input, expectedRevision, signal) {
      const q = `?expected_revision=${encodeURIComponent(String(expectedRevision))}`
      try {
        const body = await requestJson<MaskedPlatformStorageConfigWire>(
          joinUrl(baseUrl, `/admin/settings/storage${q}`),
          {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json' },
            credentials: 'include',
            body: JSON.stringify(inputToWire(input)),
            signal,
          },
          fetchImpl,
        )
        return maskedFromWire(body)
      } catch (err) {
        throw normalize(err)
      }
    },

    async testConfig(input, signal) {
      try {
        const body = await requestJson<ProbeVerdictWire>(
          joinUrl(baseUrl, '/admin/settings/storage/test'),
          {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            credentials: 'include',
            body: JSON.stringify(inputToWire(input)),
            signal,
          },
          fetchImpl,
        )
        return verdictFromWire(body)
      } catch (err) {
        throw normalize(err)
      }
    },
  }
}
