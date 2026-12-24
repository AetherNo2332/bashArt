import type { MessageKey } from '@/i18n'
import type { ModelReasoning } from './types'

/**
 * 推理强度档位（唯一真源）：控件行下拉与设置页下拉共用同一份选项声明。
 *
 * 词表对齐 Pi ThinkingLevel：off / minimal / low / medium / high / xhigh / max。
 * 具体某个模型能选哪些由模型声明的 reasoning 能力（supported + levels）决定，
 * 见 reasoningOptionsForModel；前端只按模型支持列表筛选项，不做静默改档。
 */
export type ReasoningLevel = 'off' | 'minimal' | 'low' | 'medium' | 'high' | 'xhigh' | 'max'

export interface ReasoningLevelOption {
  value: ReasoningLevel
  labelKey: MessageKey
}

export const REASONING_LEVEL_OPTIONS: readonly ReasoningLevelOption[] = [
  { value: 'off', labelKey: 'agent.reasoning.off' },
  { value: 'minimal', labelKey: 'agent.reasoning.minimal' },
  { value: 'low', labelKey: 'agent.reasoning.low' },
  { value: 'medium', labelKey: 'agent.reasoning.medium' },
  { value: 'high', labelKey: 'agent.reasoning.high' },
  { value: 'xhigh', labelKey: 'agent.reasoning.xhigh' },
  { value: 'max', labelKey: 'agent.reasoning.max' },
]

export const DEFAULT_REASONING_LEVEL: ReasoningLevel = 'off'

/** Allowed canonical levels for a model: always off plus declared levels when supported. */
export function reasoningLevelsForModel(reasoning?: ModelReasoning): ReasoningLevel[] {
  const allowed = new Set<string>(['off'])
  if (reasoning?.supported === true) {
    for (const level of reasoning.levels ?? []) allowed.add(level)
  }
  return REASONING_LEVEL_OPTIONS.filter((option) => allowed.has(option.value)).map((option) => option.value)
}

/** Options to render for one model: always contains off; other levels come from the model capability. */
export function reasoningOptionsForModel(reasoning?: ModelReasoning): ReasoningLevelOption[] {
  const allowed = new Set<string>(reasoningLevelsForModel(reasoning))
  return REASONING_LEVEL_OPTIONS.filter((option) => allowed.has(option.value))
}
