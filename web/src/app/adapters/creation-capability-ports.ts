import type { PolicySettingsPublicPort } from '@/capabilities/policysettings'
import type { CreationPorts } from '@/features/creation'

/**
 * creation 域端口组合：除欢迎页门禁外，其余能力轴沿用未接入回退；
 * `welcomeEnabled` 经 policysettings 公开读轴（`/public/welcome`）读取，fail-closed。
 * 不重写后端规则，不造本地假成功回执。
 */
export function createCreationCapabilityPorts(
  publicReader: Pick<PolicySettingsPublicPort, 'welcomeEnabled'>,
  fallback: CreationPorts,
): CreationPorts {
  return {
    ...fallback,
    welcomeEnabled: (signal) => publicReader.welcomeEnabled(signal),
  }
}
