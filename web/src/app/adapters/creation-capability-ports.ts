import type {
  FrontendModelSummaryDTO,
  LogicalModelCatalogPort,
} from '@/capabilities/logicalmodel'
import type { CreationMode, CreationPorts, ModelOption } from '@/features/creation'

/**
 * creation 域端口组合：
 * - `listModels` 经 logicalmodel 公共目录（`GET /api/models`，匿名可读）映射真实候选，
 *   只按 `capability === mode` 过滤（合格集隐含启用，不读启停态），不补造能力或价格；
 * - 其余尚无后端合同的轴沿用 fallback；`available` 也保持 fallback 原值（当前为 false），
 *   不因模型目录接通而开放提交等未接入写链路。
 * 欢迎页门禁不在这里的端口轴上：`/welcome` 路由直接消费 `/features` 的
 * `welcomeEnabled`（`RequireFeature`），不再保留独立的 `/public/welcome` 读轴。
 * 不重写后端规则，不造本地假成功回执。
 */
export function createCreationCapabilityPorts(
  fallback: CreationPorts,
  catalog?: Pick<LogicalModelCatalogPort, 'listCatalog'>,
): CreationPorts {
  return {
    ...fallback,
    listModels: async (mode, signal) => {
      // 默认按需加载公共目录适配器，保持 route-modules 现有两参调用兼容，
      // 也避免把 logicalmodel 适配器静态拖进入口壳。
      const reader = catalog ?? (await import('./logicalmodel-runtime')).appLogicalModelAdapter
      return mapCatalogModels(await reader.listCatalog(signal), mode)
    },
  }
}

function mapCatalogModels(models: readonly FrontendModelSummaryDTO[], mode: CreationMode): ModelOption[] {
  return models
    .filter((model) => model.capability === mode)
    .map((model) => ({ id: model.code, label: model.name || model.code, capability: mode }))
}
