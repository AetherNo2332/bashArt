import type { IdentityAdapter } from '@/capabilities/identity'
import type { AccountPorts, AccountProfile } from '@/features/account'

/**
 * identity 能力包 → account 域端口翻译（装配层）。
 *
 * 仅映射后端真实存在的 `GET /identity/profile`；其余账号能力（偏好 / 模型默认 /
 * 提示词模板 / Agent 记忆 / 反馈 / 推广 / 诊断）在 identity 合同无对应端点，
 * 保持 fallback（不伪造成功）。
 *
 * 后端缺口：identity `Profile` 不返回头像 URL（头像经二进制 `GET /identity/avatar`
 * 下发，需另经 blob URL 装配）与 OAuth 绑定提供方，因此 `avatarUrl` / `oauthProvider`
 * 暂为 null，登记于 FE713 台账。
 */
export type AccountIdentityCapability = Pick<IdentityAdapter, 'getProfile'>

export function createAccountCapabilityPorts(
  identity: AccountIdentityCapability,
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
  }
}