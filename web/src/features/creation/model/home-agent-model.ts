import type { ModelReasoningCapability, ReasoningLevel } from '@/lib/reasoning-levels'

/** Reasoning capability metadata declared by a public text model. */
export type HomeAgentModelReasoning = ModelReasoningCapability

/** Canonical Pi ThinkingLevel vocabulary used by the landing Hero reasoning picker. */
export type HomeAgentReasoningLevel = ReasoningLevel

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
