/**
 * providercatalog 能力包客户端端口（目录浏览 / Key 校验 / 一键安装同属一条管理轴）。
 *
 * 四个操作共用同一份失败分类 `ProviderCatalogError`（403 / 400 / 404 / 409 / 502|503），
 * 故一条窄接口承载；真实 HTTP 适配在 `adapter.ts`，实现由 app 装配层注入。
 */

import type {
  ProviderCatalogInstallInputDTO,
  ProviderCatalogInstallResultDTO,
  ProviderCatalogVerifyResultDTO,
  ProviderCatalogViewDTO,
} from './contracts'

export interface ProviderCatalogPort {
  /** 读取服务商目录；后端来源 live / cache / unavailable / disabled 由 view.source 表达。 */
  getCatalog(signal?: AbortSignal): Promise<ProviderCatalogViewDTO>
  /** 主动刷新上游目录并回读；失败抛分类化 ProviderCatalogError。 */
  refreshCatalog(signal?: AbortSignal): Promise<ProviderCatalogViewDTO>
  /** 用给定 API Key 试连上游模型列表；凭据无效抛 invalid_credentials，不伪造通过。 */
  verifyKey(
    providerId: string,
    apiKey: string,
    signal?: AbortSignal,
  ): Promise<ProviderCatalogVerifyResultDTO>
  /** 按选定模型与加价率一键安装渠道；失败抛分类化 ProviderCatalogError。 */
  install(
    providerId: string,
    input: ProviderCatalogInstallInputDTO,
    signal?: AbortSignal,
  ): Promise<ProviderCatalogInstallResultDTO>
}
