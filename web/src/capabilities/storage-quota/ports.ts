/**
 * storage-quota 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 *
 * 轴划分（对齐后端 `api/contract.go`）：
 * - 用户读轴：本人用量 / 额度 / 只读态与本人账本；
 * - 管理读轴：单用户用量概览与完整账本；
 * - 管理写轴：发放 / 撤销额度（不重算单价与账本规则，只透传后端分类结果）。
 */

import type {
  IssueGrantRequest,
  StorageQuotaGrant,
  StorageQuotaOverview,
  StorageQuotaStatus,
} from './contracts'

/** 用户读轴：当前账号配额读模型与本人发放记录。 */
export interface StorageQuotaUserReadPort {
  /** `GET /storage-quota/status`：用量 / 预留 / 有效 / 基础容量与宽限、只读判定。 */
  status(signal?: AbortSignal): Promise<StorageQuotaStatus>
  /** `GET /storage-quota/grants`：本人账本列表，最新在前。 */
  listMyGrants(signal?: AbortSignal): Promise<StorageQuotaGrant[]>
}

/** 管理读轴：跨用户读取用量概览与账本。 */
export interface StorageQuotaAdminReadPort {
  /** `GET /storage-quota/admin/users/{id}/storage`：单用户概览与账本。 */
  overview(userId: string, signal?: AbortSignal): Promise<StorageQuotaOverview>
}

/** 管理写轴：发放与撤销额度。 */
export interface StorageQuotaAdminWritePort {
  /** `POST /storage-quota/admin/users/{id}/storage-grants`：发放额度；返回新账本行。 */
  issueGrant(
    userId: string,
    req: IssueGrantRequest,
    signal?: AbortSignal,
  ): Promise<StorageQuotaGrant>
  /** `POST /storage-quota/admin/users/{id}/storage-grants/{grantId}/revoke`：撤销指定额度。 */
  revokeGrant(
    userId: string,
    grantId: string,
    reason: string,
    signal?: AbortSignal,
  ): Promise<void>
}
