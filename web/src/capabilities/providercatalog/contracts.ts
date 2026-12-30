/**
 * providercatalog 能力包 wire 合同（服务端目录 / 试连 / 一键安装轴）。
 *
 * 对齐口径：
 * - wire DTO 由后端声明生成物提供，落点 `./generated/contracts.ts`（`// Code generated`
 *   标记，真源 `backend/capability/providercatalog/api/contract.go`）；本文件以 `*Wire`
 *   别名转发，DTO 投影派生自 wire 别名，不再手写 wire 字段清单；
 * - 本文件保留前端窄投影（`ProviderCatalogSource`）与分类化错误；
 * - 端点：`GET /admin/provider-catalog`、`POST /admin/provider-catalog/refresh`、
 *   `POST /admin/provider-catalog/{id}/verify`、`POST /admin/provider-catalog/{id}/install`。
 * 本包只承载线格式与分类化错误，不含页面语义、定价规则或本地缓存。
 */

// ---------------------------------------------------------------------------
// wire DTO（转发自生成物；字段名与后端 Go json tag 一致）
// ---------------------------------------------------------------------------

import type {
  CatalogView as CatalogViewWire,
  InstallModel as InstallModelWire,
  InstallRequest as InstallRequestWire,
  InstallResult as InstallResultWire,
  KeyGuide as KeyGuideWire,
  Model as ModelWire,
  PriceTier as PriceTierWire,
  PriceTierSelector as PriceTierSelectorWire,
  Provider as ProviderWire,
  Tag as TagWire,
  VerifyRequest as VerifyRequestWire,
  VerifyResult as VerifyResultWire,
} from './generated/contracts'

export type {
  CatalogViewWire,
  InstallModelWire,
  InstallRequestWire,
  InstallResultWire,
  KeyGuideWire,
  ModelWire,
  PriceTierWire,
  PriceTierSelectorWire,
  ProviderWire,
  TagWire,
  VerifyRequestWire,
  VerifyResultWire,
}

// ---------------------------------------------------------------------------
// 目录视图 / 模型 / 价格档 DTO 投影（派生自 wire 别名）
// ---------------------------------------------------------------------------

/** 目录来源窄联合；生成物 `CatalogView.source` 为 `string`，本包按已知取值做类型窄化。 */
export type ProviderCatalogSource = 'live' | 'cache' | 'unavailable' | 'disabled'

/** 目录标签。 */
export type ProviderCatalogTagDTO = TagWire

/** 服务商 Key 获取指引。 */
export type ProviderCatalogKeyGuideDTO = KeyGuideWire

/** 规格价格档；selector 为生成物 `PriceTierSelector` 强类型选择器（后端 wire 值 struct，恒为对象，非空）。 */
export type ProviderCatalogPriceTierDTO = Pick<
  PriceTierWire,
  Exclude<keyof PriceTierWire, 'selector'>
> & {
  selector: PriceTierSelectorWire
}

/** 服务商目录模型行。 */
export type ProviderCatalogModelDTO = Pick<
  ModelWire,
  Exclude<keyof ModelWire, 'price_tiers'>
> & {
  price_tiers: ProviderCatalogPriceTierDTO[]
}

/** 服务商目录行。 */
export type ProviderCatalogProviderDTO = Pick<
  ProviderWire,
  Exclude<keyof ProviderWire, 'models'>
> & {
  models: ProviderCatalogModelDTO[]
}

/** 目录视图；`source` 窄化为 `ProviderCatalogSource`，`providers` 派生自包内投影 DTO。 */
export type ProviderCatalogViewDTO = Pick<
  CatalogViewWire,
  Exclude<keyof CatalogViewWire, 'source' | 'providers'>
> & {
  source: ProviderCatalogSource
  providers: ProviderCatalogProviderDTO[]
}

/** 试连回执。 */
export type ProviderCatalogVerifyResultDTO = VerifyResultWire

/** 待安装模型行。 */
export type ProviderCatalogInstallModelDTO = InstallModelWire

/** 一键安装载荷（wire snake_case，键 `api_key` 不变）。 */
export type ProviderCatalogInstallInputDTO = InstallRequestWire

/** 一键安装回执。 */
export type ProviderCatalogInstallResultDTO = InstallResultWire

/** 试连请求载荷（wire `{ api_key }`）；供适配器 body 标注引用。 */
export type ProviderCatalogVerifyRequestDTO = VerifyRequestWire

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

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
