/**
 * 轴：服务商目录向导（浏览 / 刷新 / Key 校验 / 一键安装）。
 *
 * 归属：providercatalog 能力包（`GET /admin/provider-catalog`、
 * `POST /admin/provider-catalog/refresh`、`.../{id}/verify`、`.../{id}/install`）。
 *
 * 可用性表达：目录读轴未接通 / 403 / 502|503 返回分类化失败
 * `AdminProviderCatalogLoadResult`（ok:false），不返回空目录冒充已接通；
 * 后端主动返回 `source: 'unavailable' | 'disabled'` 时仍为 ok:true，
 * 由面板如实展示 notice。校验与安装写轴同样返回判别联合，不造假成功。
 */

import type {
  AdminProviderCatalogInstallDraft,
  AdminProviderCatalogInstallOutcome,
  AdminProviderCatalogLoadResult,
  AdminProviderCatalogVerifyOutcome,
} from '../types'

/** 服务商目录向导端口：一条管理轴，实现由 app 装配层注入。 */
export interface ProviderCatalogPorts {
  /** 读取目录；失败返回分类化原因。 */
  getProviderCatalog(): Promise<AdminProviderCatalogLoadResult>
  /** 刷新上游目录并回读；失败返回分类化原因。 */
  refreshProviderCatalog(): Promise<AdminProviderCatalogLoadResult>
  /** 用给定 API Key 试连；凭据无效返回 invalid_credentials，不伪造通过。 */
  verifyProviderCatalogKey(
    providerId: string,
    apiKey: string,
  ): Promise<AdminProviderCatalogVerifyOutcome>
  /** 按选定模型与加价率一键安装渠道；成功携带服务端回执。 */
  installProviderCatalog(
    providerId: string,
    draft: AdminProviderCatalogInstallDraft,
  ): Promise<AdminProviderCatalogInstallOutcome>
}
