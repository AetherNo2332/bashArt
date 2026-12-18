import type { ModelOption, ModelRequirements } from './types'

/**
 * 模型选择纯投影：目录按能力需求过滤、默认模型解析。
 * 模型 → 能力 / 路由映射只收敛在本文件；UI 只读结果，不另拼映射表。
 */

export function supportsRequirements(option: ModelOption, requirements: ModelRequirements): boolean {
  const req = option.requirements
  if (requirements.text && !req.text) return false
  if (requirements.toolCalling && !req.toolCalling) return false
  if (requirements.streamOutput && !req.streamOutput) return false
  if (requirements.vision && !req.vision) return false
  return true
}

export function filterModelsByRequirements(
  options: readonly ModelOption[],
  requirements: ModelRequirements,
): ModelOption[] {
  return options.filter((option) => supportsRequirements(option, requirements))
}

/** 默认模型：优先指定 id，否则取目录首个满足需求的选项。 */
export function resolveDefaultModel(
  options: readonly ModelOption[],
  requirements: ModelRequirements,
  preferredId?: string,
): ModelOption | undefined {
  if (preferredId) {
    const preferred = options.find((option) => option.id === preferredId)
    if (preferred && supportsRequirements(preferred, requirements)) return preferred
  }
  return filterModelsByRequirements(options, requirements)[0]
}
