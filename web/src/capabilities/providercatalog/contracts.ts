/**
 * providercatalog 能力包 wire 合同（服务端目录 / 试连 / 一键安装轴）。
 *
 * 字段名逐字对齐后端 `capability/providercatalog` 的 JSON tag（snake_case）：
 * `GET /admin/provider-catalog`、`POST /admin/provider-catalog/refresh`、
 * `POST /admin/provider-catalog/{id}/verify`、`POST /admin/provider-catalog/{id}/install`。
 * 本包只承载线格式与分类化错误，不含页面语义、定价规则或本地缓存。
 */

export type ProviderCatalogSource = 'live' | 'cache' | 'unavailable' | 'disabled'

export interface ProviderCatalogTagDTO {
  id: string
  label: string
  tone: string
}

export interface ProviderCatalogPriceTierDTO {
  selector: Record<string, unknown> | null
  billing_mode: string
  cost_unit_microcredits: number
  cost_input_microcredits: number
  cost_output_microcredits: number
  cost_cached_microcredits: number
}

export interface ProviderCatalogModelDTO {
  model_key: string
  provider_model_key: string
  display_name: string
  capability: string
  protocol: string
  description: string
  icon: string
  supported: boolean
  unsupported_reason: string
  price_tiers: ProviderCatalogPriceTierDTO[]
}

export interface ProviderCatalogKeyGuideDTO {
  url: string
  steps: string[]
  key_pattern: string
  promo: string
}

export interface ProviderCatalogProviderDTO {
  id: string
  name: string
  tags: string[]
  logo: string
  summary: string
  website: string
  starts_at: string
  ends_at: string
  permanent: boolean
  base_url: string
  key_guide: ProviderCatalogKeyGuideDTO
  models: ProviderCatalogModelDTO[]
  installed_count: number
}

export interface ProviderCatalogViewDTO {
  source: ProviderCatalogSource
  notice?: string
  updated_at?: string
  fetched_at?: string
  tags: ProviderCatalogTagDTO[]
  providers: ProviderCatalogProviderDTO[]
}

export interface ProviderCatalogVerifyResultDTO {
  upstream_model_count: number
  available_models: string[]
  missing_models: string[]
}

export interface ProviderCatalogInstallModelDTO {
  model_key: string
  markup_percent: number | null
}

export interface ProviderCatalogInstallInputDTO {
  name: string
  api_key: string
  markup_percent: number
  models: ProviderCatalogInstallModelDTO[]
  enabled: boolean
}

export interface ProviderCatalogInstallResultDTO {
  channel_id: string
  channel_name: string
  installed_model_count: number
}

/** 机器可读失败分类：403 / 400 / 404 / 409 / 502|503 与传输失败各自独立。 */
export type ProviderCatalogErrorCode =
  | 'forbidden'
  | 'invalid_input'
  | 'not_found'
  | 'conflict'
  | 'unavailable'
  | 'invalid_credentials'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export class ProviderCatalogError extends Error {
  readonly kind: ProviderCatalogErrorCode
  readonly status: number
  readonly code: string

  constructor(kind: ProviderCatalogErrorCode, status: number, code: string, message: string) {
    super(message)
    this.name = 'ProviderCatalogError'
    this.kind = kind
    this.status = status
    this.code = code
  }
}

/** HTTP status + wire code → 分类 kind；code 优先于 status，未知归 unknown。 */
export function classifyProviderCatalogError(
  status: number,
  code: string,
  message: string,
): ProviderCatalogError {
  let kind: ProviderCatalogErrorCode
  switch (code) {
    case 'providercatalog.invalid_credentials':
      kind = 'invalid_credentials'
      break
    case 'providercatalog.invalid_input':
      kind = 'invalid_input'
      break
    case 'providercatalog.not_found':
      kind = 'not_found'
      break
    case 'providercatalog.conflict':
      kind = 'conflict'
      break
    case 'providercatalog.unavailable':
      kind = 'unavailable'
      break
    default:
      switch (status) {
        case 400:
          kind = 'invalid_input'
          break
        case 403:
          kind = 'forbidden'
          break
        case 404:
          kind = 'not_found'
          break
        case 409:
          kind = 'conflict'
          break
        case 502:
        case 503:
          kind = 'unavailable'
          break
        default:
          kind = 'unknown'
      }
  }
  return new ProviderCatalogError(kind, status, code, message)
}
