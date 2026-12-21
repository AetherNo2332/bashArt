import type { CanvasOption, ModelOption, TaskItem } from './types'

/**
 * 用真实目录（`/api/models`、`/api/canvases`）补全任务的展示名。
 *
 * 适配器映射的 `modelName` / `canvasName` 是真实 wire 标识的临时展示值
 * （冻结模型键 / 画布 id）；目录命中时替换为目录名称，目录缺失或失败时保留原值，
 * 不编造名称。纯函数，不发起 IO。
 */
export function applyCatalogNames(
  items: readonly TaskItem[],
  models: readonly ModelOption[],
  canvases: readonly CanvasOption[],
): TaskItem[] {
  if (models.length === 0 && canvases.length === 0 && items.length === 0) return []
  if (models.length === 0 && canvases.length === 0) return [...items]
  const modelNames = new Map(models.map((model) => [model.id, model.name]))
  const canvasNames = new Map(canvases.map((canvas) => [canvas.id, canvas.name]))
  return items.map((item) => {
    const modelName = item.modelId !== '' ? modelNames.get(item.modelId) : undefined
    const canvasName = item.canvasId !== '' ? canvasNames.get(item.canvasId) : undefined
    const nextModelName = modelName ?? item.modelName
    const nextCanvasName = canvasName ?? item.canvasName
    if (nextModelName === item.modelName && nextCanvasName === item.canvasName) return item
    return { ...item, modelName: nextModelName, canvasName: nextCanvasName }
  })
}

/**
 * 合并列表行与快照投影：快照是执行 / 计费 / 资源 / 动作提示的权威；
 * 快照合同不含而列表冻结的提交身份（logical model / routed model / 画布 target /
 * operation / capability 展示名）从打开详情时的列表项保留。任一侧缺省即回退，
 * 不伪造服务端事实。
 */
export function mergeTaskDetail(base: TaskItem | null, detail: TaskItem): TaskItem {
  if (base === null || base.id !== detail.id) return detail
  return {
    ...detail,
    title: base.title || detail.title,
    capability: detail.capability || base.capability,
    operation: detail.operation ?? base.operation,
    modelId: detail.modelId || base.modelId,
    modelKey: detail.modelKey || base.modelKey,
    // 快照没有目录名称，只能给出画布 id 占位；列表项已解析的目录名称优先，避免用 id 覆盖标题。
    modelName: base.modelName || detail.modelName,
    canvasId: detail.canvasId || base.canvasId,
    canvasName: base.canvasName || detail.canvasName,
    businessRef: detail.businessRef ?? base.businessRef,
    prompt: detail.prompt || base.prompt,
    credits: detail.credits ?? base.credits,
    billing: detail.billing ?? base.billing,
    createdAt: detail.createdAt || base.createdAt,
    updatedAt: detail.updatedAt || base.updatedAt,
    completedAt: detail.completedAt ?? base.completedAt,
  }
}
