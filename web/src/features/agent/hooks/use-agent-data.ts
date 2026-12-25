import { useEffect } from 'react'
import { useStore } from 'zustand'
import { isUnavailableTransport } from '../api/unavailable-ports'
import type { AgentPorts } from '../api/ports'
import { reasoningLevelsForModel } from '../model/reasoning-options'
import { useAgentStore, type AgentStoreApi } from '../model/store'
import type { AgentPanelDeclaration } from '../model/types'

/**
 * 会话 / 目录数据装载：经端口打开会话快照，拉取模型 / 技能 / 会话列表。
 * 后端缺口未接时（unavailable transport）保持空态，不造伪数据；请求编排只在本 hook。
 *
 * mode:
 * - 'restore-latest'（默认，悬浮面板）：恢复最近会话 + 模型 / 技能 / 会话列表；
 * - 'blank'（/agent/new）：仅拉取模型与会话列表（platform 默认不调 listSkills），不调 openSession；
 * - 'by-id'（/agent/:sessionId）：按指定 id 调 loadSession；若 sessionId 与当前 store 相同则跳过重拉，
 *   保护新建会话回填 URL 时不中断正在流式的 SSE。
 */

export type AgentDataMode = 'restore-latest' | 'blank' | 'by-id'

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
  sessionId?: string
  /** 覆盖是否拉取技能目录；默认 restore-latest 或非 platform scope 才拉取。 */
  loadSkills?: boolean
}): { connected: boolean } {
  const declaration = args.declaration
  const transport = args.ports.transport
  const dataStore = args.store ?? useAgentStore
  const mode: AgentDataMode = args.mode ?? 'restore-latest'
  const targetSessionId = args.sessionId?.trim() ?? ''
  const connected = !isUnavailableTransport(transport)
  const shouldLoadSkills =
    args.loadSkills ?? (mode === 'restore-latest' || declaration?.scope.kind !== 'platform')

  const setSessionId = useStore(dataStore, (state) => state.setSessionId)
  const setRun = useStore(dataStore, (state) => state.setRun)
  const setModelId = useStore(dataStore, (state) => state.setModelId)
  const setReasoningLevel = useStore(dataStore, (state) => state.setReasoningLevel)
  const setSkillIds = useStore(dataStore, (state) => state.setSkillIds)
  const setMessages = useStore(dataStore, (state) => state.setMessages)
  const setApproval = useStore(dataStore, (state) => state.setApproval)
  const setContext = useStore(dataStore, (state) => state.setContext)
  const setCapabilities = useStore(dataStore, (state) => state.setCapabilities)
  const setTrace = useStore(dataStore, (state) => state.setTrace)
  const setModels = useStore(dataStore, (state) => state.setModels)
  const setSkills = useStore(dataStore, (state) => state.setSkills)
  const setSessions = useStore(dataStore, (state) => state.setSessions)
  const setDataLoading = useStore(dataStore, (state) => state.setDataLoading)
  const setDataError = useStore(dataStore, (state) => state.setDataError)

  useEffect(() => {
    if (!connected || !declaration) return
    let cancelled = false
    const controller = new AbortController()

    transport
      .listModels(declaration.scope, controller.signal)
      .then((list) => {
        if (cancelled) return
        setModels(list)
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
          const allowed = reasoningLevelsForModel(resolved.reasoning) as string[]
          const preferred = resolved.reasoning?.default
          const next = typeof preferred === 'string' && allowed.includes(preferred) ? preferred : 'off'
          if (next !== state.reasoningLevel) setReasoningLevel(next, { explicit: false })
        }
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

  useEffect(() => {
    if (!connected || !declaration) return
    if (mode === 'blank') return

    if (mode === 'by-id') {
      if (targetSessionId === '') return
      // 刚由当前实例 startPrompt / switchSession 落地的会话 id：跳过重拉，保护活跃 SSE 不被中断。
      if (targetSessionId === dataStore.getState().sessionId) return
      if (typeof transport.loadSession !== 'function') {
        setDataError('open-session')
        setDataLoading(false)
        return
      }
      let cancelled = false
      const controller = new AbortController()
      setDataLoading(true)
      setDataError(null)

      transport
        .loadSession(targetSessionId, controller.signal)
        .then((snapshot) => {
          if (cancelled) return
          setDataLoading(false)
          setSessionId(snapshot.sessionId)
          if (snapshot.run) setRun(snapshot.run.runId, snapshot.run.status)
          else setRun(null, null)
          if (snapshot.modelId) setModelId(snapshot.modelId)
          if (snapshot.reasoningLevel) setReasoningLevel(snapshot.reasoningLevel, { explicit: true })
          if (snapshot.skillIds) setSkillIds(snapshot.skillIds)
          setMessages(snapshot.messages)
          setApproval(snapshot.approval)
          setContext(snapshot.context)
          setCapabilities(snapshot.capabilities)
          setTrace(snapshot.trace.stats, snapshot.trace.rows)
        })
        .catch((error) => {
          if (!cancelled && !controller.signal.aborted) {
            setDataError(classifyLoadSessionError(error))
            setDataLoading(false)
          }
        })

      return () => {
        cancelled = true
        controller.abort()
        setDataLoading(false)
      }
    }

    let cancelled = false
    const controller = new AbortController()
    setDataLoading(true)
    setDataError(null)

    transport
      .openSession(declaration, controller.signal)
      .then((snapshot) => {
        if (cancelled) return
        setDataLoading(false)
        setSessionId(snapshot.sessionId)
        if (snapshot.run) setRun(snapshot.run.runId, snapshot.run.status)
        if (snapshot.modelId) setModelId(snapshot.modelId)
        if (snapshot.reasoningLevel) setReasoningLevel(snapshot.reasoningLevel, { explicit: true })
        if (snapshot.skillIds) setSkillIds(snapshot.skillIds)
        setMessages(snapshot.messages)
        setApproval(snapshot.approval)
        setContext(snapshot.context)
        setCapabilities(snapshot.capabilities)
        setTrace(snapshot.trace.stats, snapshot.trace.rows)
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
    targetSessionId,
    setSessionId,
    setRun,
    setSkillIds,
    setMessages,
    setApproval,
    setContext,
    setCapabilities,
    setTrace,
    setDataLoading,
    setDataError,
  ])

  return { connected }
}
