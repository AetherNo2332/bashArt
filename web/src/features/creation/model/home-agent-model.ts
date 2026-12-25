import type { MessageKey } from '@/i18n'

/** Reasoning capability metadata declared by a public text model. */
export interface HomeAgentModelReasoning {
  supported: boolean
  levels?: readonly string[]
  default?: string
}

/** Narrow public text model option accepted by the landing HomePage Hero. */
export interface HomeAgentModelOption {
  id: string
  label: string
  reasoning?: HomeAgentModelReasoning
}

/** Options forwarded when starting an Agent conversation from the landing Hero. */
export interface HomeAgentStartOptions {
  modelId?: string
  reasoningLevel?: string
}

/** Canonical Pi ThinkingLevel vocabulary used by the landing Hero reasoning picker. */
export type HomeAgentReasoningLevel =
  | 'off'
  | 'minimal'
  | 'low'
  | 'medium'
  | 'high'
  | 'xhigh'
  | 'max'

export interface HomeAgentReasoningOption {
  value: HomeAgentReasoningLevel
  labelKey: MessageKey
}

export const HOME_AGENT_REASONING_OPTIONS: readonly HomeAgentReasoningOption[] = [
  { value: 'off', labelKey: 'creation.home.reasoning.off' },
  { value: 'minimal', labelKey: 'creation.home.reasoning.minimal' },
  { value: 'low', labelKey: 'creation.home.reasoning.low' },
  { value: 'medium', labelKey: 'creation.home.reasoning.medium' },
  { value: 'high', labelKey: 'creation.home.reasoning.high' },
  { value: 'xhigh', labelKey: 'creation.home.reasoning.xhigh' },
  { value: 'max', labelKey: 'creation.home.reasoning.max' },
]

export const DEFAULT_HOME_AGENT_REASONING_LEVEL: HomeAgentReasoningLevel = 'off'

/** Allowed reasoning levels for a model: always 'off' plus declared levels when supported. */
export function homeAgentReasoningLevelsForModel(
  reasoning?: HomeAgentModelReasoning,
): HomeAgentReasoningLevel[] {
  const allowed = new Set<string>(['off'])
  if (reasoning?.supported === true) {
    for (const level of reasoning.levels ?? []) allowed.add(level)
  }
  return HOME_AGENT_REASONING_OPTIONS
    .filter((option) => allowed.has(option.value))
    .map((option) => option.value)
}

/** Selectable reasoning options for a model. */
export function homeAgentReasoningOptionsForModel(
  reasoning?: HomeAgentModelReasoning,
): HomeAgentReasoningOption[] {
  const allowed = new Set<string>(homeAgentReasoningLevelsForModel(reasoning))
  return HOME_AGENT_REASONING_OPTIONS.filter((option) => allowed.has(option.value))
}

/** Pick a valid reasoning level for a model: keep current if valid, else declared default, else 'off'. */
export function resolveHomeAgentReasoningLevel(
  reasoning: HomeAgentModelReasoning | undefined,
  current: string,
): HomeAgentReasoningLevel {
  const allowed = homeAgentReasoningLevelsForModel(reasoning)
  if ((allowed as readonly string[]).includes(current)) {
    return current as HomeAgentReasoningLevel
  }
  const preferred = reasoning?.default
  if (typeof preferred === 'string' && (allowed as readonly string[]).includes(preferred)) {
    return preferred as HomeAgentReasoningLevel
  }
  return DEFAULT_HOME_AGENT_REASONING_LEVEL
}
