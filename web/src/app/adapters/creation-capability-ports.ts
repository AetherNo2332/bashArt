import type {
  LogicalModelCatalogPort,
  LogicalModelDTO,
} from '@/capabilities/logicalmodel'
import type { PolicySettingsPublicPort } from '@/capabilities/policysettings'
import type { CreationMode, CreationPorts, ModelOption } from '@/features/creation'

/**
 * creation 域端口组合：
 * - `welcomeEnabled` 经 policysettings 公开读轴（`/public/welcome`）读取，fail-closed；
 * - `listModels` 经 logicalmodel 公共目录（`GET /api/models`，匿名可读）映射真实候选，
 *   只按 `enabled` + `capability === mode` 过滤，不补造能力或价格；
 * - 其余尚无后端合同的轴沿用 fallback；`available` 也保持 fallback 原值（当前为 false），
 *   不因模型目录接通而开放提交等未接入写链路。
 * 不重写后端规则，不造本地假成功回执。
 */
export function createCreationCapabilityPorts(
  publicReader: Pick<PolicySettingsPublicPort, 'welcomeEnabled'>,
  fallback: CreationPorts,
  catalog?: Pick<LogicalModelCatalogPort, 'listCatalog'>,
): CreationPorts {
  return {
    ...fallback,
    welcomeEnabled: (signal) => publicReader.welcomeEnabled(signal),
    listModels: async (mode, signal) => {
      // 默认按需加载公共目录适配器，保持 route-modules 现有两参调用兼容，
      // 也避免把 logicalmodel 适配器静态拖进入口壳。
      const reader = catalog ?? (await import('./logicalmodel-runtime')).appLogicalModelAdapter
      return mapCatalogModels(await reader.listCatalog(signal), mode)
    },
  }
}

function mapCatalogModels(models: readonly LogicalModelDTO[], mode: CreationMode): ModelOption[] {
  return models
    .filter((model) => model.enabled && model.capability === mode)
    .map((model) => ({ id: model.code, label: model.name || model.code, capability: mode }))
}
