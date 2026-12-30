import { useEffect, useState } from 'react'
import { useStore } from 'zustand'
import { isUnavailableTransport } from '../api/unavailable-ports'
import type { AgentPorts } from '../api/ports'
import { resolveReasoningLevel } from '@/lib/reasoning-levels'
import { subscribeSkillsChanged } from '@/lib/skills-events'
import { applySessionSnapshot } from '../model/session-snapshot'
import { useAgentStore, type AgentStoreApi } from '../model/store'
import type { AgentPanelDeclaration } from '../model/types'

/**
 * 会话 / 目录数据装载：经端口打开会话快照，拉取模型 / 技能 / 会话列表。
 * 后端缺口未接时（unavailable transport）保持空态，不造伪数据；请求编排只在本 hook。
 *
 * mode:
 * - 'restore-latest'（默认，悬浮面板）：恢复最近会话 + 模型 / 技能 / 会话列表；
 * - 'blank'（/agent/new）：仅拉取模型与会话列表（platform 默认不调 listSkills），不调 openSession。
 * 切换指定会话统一走 `useAgentConversation.switchSession`（共用 `applySessionSnapshot`）。
 */

export type AgentDataMode = 'restore-latest' | 'blank'

export function classifyLoadSessionError(
  error: unknown,
): 'session-not-found' | 'session-forbidden' | 'open-session' {
  if (typeof error === 'object' && error !== null) {
    const record = error as { kind?: unknown; status?: unknown }
    if (record.kind === 'not_found' || record.status === 404) return 'session-not-found'
    if (record.kind === 'forbidden' || record.status === 403) return 'session-forbidden'
  }
  return 'open-session'
}

export function useAgentData(args: {
  ports: AgentPorts
  declaration: AgentPanelDeclaration | null
  store?: AgentStoreApi
  mode?: AgentDataMode
  /** 覆盖是否拉取技能目录；默认 restore-latest 或非 platform scope 才拉取。 */
  loadSkills?: boolean
}): { connected: boolean } {
  const declaration = args.declaration
  const transport = args.ports.transport
  const dataStore = args.store ?? useAgentStore
  const mode: AgentDataMode = args.mode ?? 'restore-latest'
  const connected = !isUnavailableTransport(transport)
  const shouldLoadSkills =
    args.loadSkills ?? (mode === 'restore-latest' || declaration?.scope.kind !== 'platform')

  const models = useStore(dataStore, (state) => state.models)
  const modelId = useStore(dataStore, (state) => state.modelId)
  const setModelId = useStore(dataStore, (state) => state.setModelId)
  const setReasoningLevel = useStore(dataStore, (state) => state.setReasoningLevel)
  const setModels = useStore(dataStore, (state) => state.setModels)
  const setSkills = useStore(dataStore, (state) => state.setSkills)
  const setSessions = useStore(dataStore, (state) => state.setSessions)
  const setDataLoading = useStore(dataStore, (state) => state.setDataLoading)
  const setDataError = useStore(dataStore, (state) => state.setDataError)

  const reconcileModelPreference = (list: typeof models) => {
    const state = dataStore.getState()
    const current = state.modelId
    if (list.length === 0) {
      if (current !== undefined) setModelId(undefined)
      return
    }
    const resolved =
      current !== undefined ? list.find((model) => model.id === current) ?? list[0] : list[0]
    if (resolved && resolved.id !== current) setModelId(resolved.id)
    if (!state.reasoningExplicit && resolved) {
      // 未显式选档时优先模型声明的 default（合法），否则回落 off。
      const next = resolveReasoningLevel(resolved.reasoning, '')
      if (next !== state.reasoningLevel) setReasoningLevel(next, { explicit: false })
    }
  }

  // 模型目录与会话偏好双向竞态收敛：无论 listModels 还是 loadSession/openSession 先完成，
  // 只要目录已加载且当前 modelId 缺失或不在目录内，统一回退到目录首项。
  useEffect(() => {
    if (models.length === 0) return
    reconcileModelPreference(models)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [models, modelId, setModelId, setReasoningLevel, dataStore])

  useEffect(() => {
    if (!connected || !declaration) return
    let cancelled = false
    const controller = new AbortController()

    transport
      .listModels(declaration.scope, controller.signal)
      .then((list) => {
        if (cancelled) return
        setModels(list)
        reconcileModelPreference(list)
      })
      .catch(() => {
        // 公开模型目录失败 / 未登录：保持诚实空态（选择器显示不可用），不造候选。
        if (!cancelled && !controller.signal.aborted) setModels([])
      })

    if (shouldLoadSkills) {
      transport
        .listSkills(declaration.scope, controller.signal)
        .then((list) => {
          if (!cancelled) setSkills(list)
        })
        .catch(() => {
          if (!cancelled && !controller.signal.aborted) setSkills([])
        })
    }

    transport
      .listSessions(declaration.scope, controller.signal)
      .then((list) => {
        if (!cancelled) setSessions(list)
      })
      .catch(() => {
        if (!cancelled && !controller.signal.aborted) setSessions([])
      })

    return () => {
      cancelled = true
      controller.abort()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    connected,
    declaration,
    transport,
    dataStore,
    shouldLoadSkills,
    setModelId,
    setReasoningLevel,
    setModels,
    setSkills,
    setSessions,
  ])

  const [skillsVersion, setSkillsVersion] = useState(0)

  useEffect(() => {
    if (!connected || !declaration || !shouldLoadSkills) return
    return subscribeSkillsChanged(() => setSkillsVersion((version) => version + 1))
  }, [connected, declaration, shouldLoadSkills])

  useEffect(() => {
    if (!connected || !declaration || !shouldLoadSkills || skillsVersion === 0) return
    let cancelled = false
    const controller = new AbortController()
    transport
      .listSkills(declaration.scope, controller.signal)
      .then((list) => {
        if (!cancelled) setSkills(list)
      })
      .catch(() => {
        if (!cancelled && !controller.signal.aborted) setSkills([])
      })
    return () => {
      cancelled = true
      controller.abort()
    }
  }, [connected, declaration, shouldLoadSkills, skillsVersion, transport, setSkills])

  useEffect(() => {
    if (!connected || !declaration) return
    if (mode === 'blank') return

    let cancelled = false
    const controller = new AbortController()
    setDataLoading(true)
    setDataError(null)

    transport
      .openSession(declaration, controller.signal)
      .then((snapshot) => {
        if (cancelled) return
        // 恢复最近会话是异步读：若用户在这期间已经首发新消息 / 切到别的会话，迟到快照
        // 不得覆盖当前的会话、消息或 active run（新发送自己的追踪优先）。
        const live = dataStore.getState()
        if (live.sessionId !== snapshot.sessionId) {
          if (live.sessionId !== '') return
          if (live.messages.length > 0 || live.runId !== null || live.approval !== null) return
        }
        setDataLoading(false)
        applySessionSnapshot(dataStore, snapshot)
      })
      .catch(() => {
        if (!cancelled && !controller.signal.aborted) {
          setDataError('open-session')
          setDataLoading(false)
        }
      })

    return () => {
      cancelled = true
      controller.abort()
      setDataLoading(false)
    }
  }, [
    connected,
    declaration,
    transport,
    dataStore,
    mode,
    setDataLoading,
    setDataError,
  ])

  return { connected }
}
