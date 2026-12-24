/**
 * 逻辑模型能力规格的列表 / 表单视图派生纯逻辑：JSON 解析与摘要令牌。
 *
 * 无 IO、无 React、无译文；摘要只产出结构化令牌（名称 + 区间 / 值域），
 * 文案与控件分派留在视图层，不在此复制第二份字段清单。
 */

import { parseCapabilitySpec, type CapabilitySpec } from './logical-model-form'

/** 摘要令牌：一条对应列表里的一枚标签。 */
export type SummaryToken =
  | { kind: 'operation'; name: string }
  | { kind: 'input'; name: string; min: number; max: number }
  | { kind: 'optionValues'; name: string; values: unknown[] }
  | { kind: 'optionRange'; name: string; min: number; max: number; step?: number }

/** 解析修订携带的能力规格 JSON；非法 JSON / 形状不符返回 null（视图降级为空摘要，不伪造）。 */
export function capabilitySpecFromJson(raw: string | undefined): CapabilitySpec | null {
  return parseCapabilitySpec(raw ?? '')
}

/**
 * 从规格派生摘要令牌：operations 在前，随后参考素材区间，最后参数值域 / 范围。
 * 无任何声明项时返回空数组，由视图层展示「基础能力」。
 */
export function summarizeCapabilitySpec(spec: CapabilitySpec | undefined | null): SummaryToken[] {
  if (!spec) return []
  const tokens: SummaryToken[] = []
  for (const operation of spec.operations ?? []) {
    tokens.push({ kind: 'operation', name: operation })
  }
  for (const [name, constraint] of Object.entries(spec.inputs ?? {})) {
    tokens.push({ kind: 'input', name, min: constraint.min, max: constraint.max })
  }
  for (const [name, constraint] of Object.entries(spec.options ?? {})) {
    if (Array.isArray(constraint.values)) {
      tokens.push({ kind: 'optionValues', name, values: constraint.values })
    } else if (typeof constraint.min === 'number' && typeof constraint.max === 'number') {
      tokens.push({
        kind: 'optionRange',
        name,
        min: constraint.min,
        max: constraint.max,
        step: constraint.step ?? undefined,
      })
    }
  }
  return tokens
}
