import type { BillingSelfReadPort } from '@/capabilities/billing'
import type { IdentityAdapter } from '@/capabilities/identity'
import {
  microcreditsToCredits,
  type AccountPorts,
  type AccountProfile,
  type WalletBalance,
  type WalletLedgerEntry,
} from '@/features/account'

/**
 * identity / billing 能力包 → account 域端口翻译（装配层）。
 *
 * 仅映射后端真实存在的端点：
 * - identity `GET /identity/profile`；
 * - billing `GET /billing/account`（本人余额）与 `GET /billing/ledger`（本人流水）。
 * 其余账号能力（偏好 / 模型默认 / 提示词模板 / Agent 记忆 / 反馈 / 推广 / 诊断）在合同无
 * 对应端点，保持 fallback（不伪造成功）。
 *
 * 后端缺口：identity `Profile` 不返回头像 URL 与 OAuth 绑定提供方，`avatarUrl` /
 * `oauthProvider` 暂为 null，登记于 FE713 台账。
 */
export type AccountIdentityCapability = Pick<IdentityAdapter, 'getProfile'>
export type AccountBillingCapability = Pick<BillingSelfReadPort, 'account' | 'ledger'>

export function createAccountCapabilityPorts(
  identity: AccountIdentityCapability,
  billing: AccountBillingCapability,
  fallback: AccountPorts,
): AccountPorts {
  return {
    ...fallback,
    async getProfile(): Promise<AccountProfile | null> {
      const profile = await identity.getProfile()
      return {
        displayName: profile.display_name.trim() || profile.username,
        email: profile.email,
        avatarUrl: null,
        oauthProvider: null,
      }
    },
    async getWalletBalance(): Promise<WalletBalance | null> {
      const account = await billing.account()
      return {
        availableCredits: microcreditsToCredits(account.AvailableMicrocredits),
        reservedCredits: microcreditsToCredits(account.ReservedMicrocredits),
      }
    },
    async getWalletLedger(query: { limit: number; offset: number }): Promise<WalletLedgerEntry[]> {
      const page = await billing.ledger({ limit: query.limit, offset: query.offset })
      const entries = page.entries ?? []
      return entries.map((entry) => ({
        id: entry.ID,
        type: entry.EntryType,
        amountCredits: microcreditsToCredits(entry.AmountMicrocredits),
        balanceAfterCredits: microcreditsToCredits(entry.AvailableAfterMicrocredits),
        memo: entry.Memo,
        referenceKey: entry.ReferenceKey,
        orderId: entry.OrderID,
        createdAt: entry.CreatedAt ? Date.parse(entry.CreatedAt) : 0,
      }))
    },
  }
}
