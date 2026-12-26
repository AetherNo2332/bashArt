import type { AgentSessionSnapshot } from '../api/ports'
import { isTerminalRunStatus } from './run-status'
import type { AgentStoreApi } from './store'

/**
 * 统一落地会话快照（`useAgentData` 恢复最近会话 与 `useAgentConversation.switchSession` 共用）。
 * - 始终重置 `skillIds` 为 `snapshot.skillIds ?? []`，避免上一会话的技能选择泄漏；
 * - 若模型目录已加载，立即校验 `snapshot.modelId`，归档/下线模型回退到目录首项；
 * - 仅保留非终态 run（终态历史 run 清空为 null，不自动重放 SSE）。
 */
export function applySessionSnapshot(
  store: AgentStoreApi,
  snapshot: AgentSessionSnapshot,
  options?: { onActiveRun?: (run: NonNullable<AgentSessionSnapshot['run']>) => void },
): void {
  const state = store.getState()
  state.setSessionId(snapshot.sessionId)
  if (snapshot.modelId) {
    const knownModels = state.models
    const valid = knownModels.length === 0 || knownModels.some((model) => model.id === snapshot.modelId)
    state.setModelId(valid ? snapshot.modelId : knownModels[0]!.id)
  }
  if (snapshot.reasoningLevel) state.setReasoningLevel(snapshot.reasoningLevel, { explicit: true })
  state.setSkillIds(snapshot.skillIds ?? [])
  state.setMessages(snapshot.messages)
  state.setApproval(snapshot.approval)
  state.setContext(snapshot.context)
  state.setCapabilities(snapshot.capabilities)
  state.setTrace(snapshot.trace.stats, snapshot.trace.rows)
  if (snapshot.run && !isTerminalRunStatus(snapshot.run.status)) {
    if (options?.onActiveRun) options.onActiveRun(snapshot.run)
    else state.setRun(snapshot.run.runId, snapshot.run.status)
  } else {
    state.setRun(null, null)
  }
}
