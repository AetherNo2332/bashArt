import type { MessageKey } from '@/i18n'

/**
 * 推理强度档位（唯一真源）：控件行下拉与设置页下拉共用同一份选项声明。
 *
 * 裁决（2026-12-17）：新项目推理强度一律用下拉选项，不复刻老项目的 Popover 滑杆；
 * 档位沿用新实现既有的三档 low / balanced / high。
 */
export type ReasoningLevel = 'low' | 'balanced' | 'high'

export interface ReasoningLevelOption {
  value: ReasoningLevel
  labelKey: MessageKey
}

export const REASONING_LEVEL_OPTIONS: readonly ReasoningLevelOption[] = [
  { value: 'low', labelKey: 'agent.reasoning.low' },
  { value: 'balanced', labelKey: 'agent.reasoning.balanced' },
  { value: 'high', labelKey: 'agent.reasoning.high' },
]

export const DEFAULT_REASONING_LEVEL: ReasoningLevel = 'balanced'