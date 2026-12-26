import type { MessageKey } from '@/i18n'

/**
 * 推理强度档位与筛选/回落规则（唯一真源）。
 *
 * 词表对齐 Pi ThinkingLevel：off / minimal / low / medium / high / xhigh / max。
 * 文案统一挂在 `app.reasoning.*`（常驻壳层词包），供 agent / creation 等域共用。
 */
export const REASONING_LEVELS = [
  'off',
  'minimal',
  'low',
  'medium',
  'high',
  'xhigh',
  'max',
] as const

export type ReasoningLevel = (typeof REASONING_LEVELS)[number]

/** 模型声明的推理能力结构（与各业务域 DTO 兼容）。 */
export interface ModelReasoningCapability {
  supported: boolean
  levels?: readonly string[]
  default?: string
}

export interface ReasoningLevelOption {
  value: ReasoningLevel
  labelKey: MessageKey
}

export const REASONING_LEVEL_OPTIONS: readonly ReasoningLevelOption[] = [
  { value: 'off', labelKey: 'app.reasoning.off' },
  { value: 'minimal', labelKey: 'app.reasoning.minimal' },
  { value: 'low', labelKey: 'app.reasoning.low' },
  { value: 'medium', labelKey: 'app.reasoning.medium' },
  { value: 'high', labelKey: 'app.reasoning.high' },
  { value: 'xhigh', labelKey: 'app.reasoning.xhigh' },
  { value: 'max', labelKey: 'app.reasoning.max' },
]

export const DEFAULT_REASONING_LEVEL: ReasoningLevel = 'off'

/** 模型允许的推理档位：恒含 `off`，其余按模型 `supported === true` 声明过滤且保持词表顺序。 */
export function reasoningLevelsForModel(reasoning?: ModelReasoningCapability): ReasoningLevel[] {
  const allowed = new Set<string>([DEFAULT_REASONING_LEVEL])
  if (reasoning?.supported === true) {
    for (const level of reasoning.levels ?? []) allowed.add(level)
  }
  return REASONING_LEVELS.filter((level) => allowed.has(level))
}

/** 供下拉渲染的模型可选推理档位。 */
export function reasoningOptionsForModel(reasoning?: ModelReasoningCapability): ReasoningLevelOption[] {
  const allowed = new Set<string>(reasoningLevelsForModel(reasoning))
  return REASONING_LEVEL_OPTIONS.filter((option) => allowed.has(option.value))
}

/** 为模型解析有效档位：当前值合法则保留，否则回落模型声明的 `default`（若合法），再否则 `off`。 */
export function resolveReasoningLevel(
  reasoning: ModelReasoningCapability | undefined,
  current: string,
): ReasoningLevel {
  const allowed = reasoningLevelsForModel(reasoning)
  if ((allowed as readonly string[]).includes(current)) {
    return current as ReasoningLevel
  }
  const preferred = reasoning?.default
  if (typeof preferred === 'string' && (allowed as readonly string[]).includes(preferred)) {
    return preferred as ReasoningLevel
  }
  return DEFAULT_REASONING_LEVEL
}
