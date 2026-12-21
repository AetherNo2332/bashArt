import { useEffect, useRef } from 'react'
import { isUnavailableTransport } from '../api/unavailable-ports'
import type { AgentPorts } from '../api/ports'
import { useAgentStore } from '../model/store'
import type { AgentPanelDeclaration } from '../model/types'

/**
 * 会话 / 目录数据装载：经端口打开会话快照，拉取模型 / 技能 / 会话列表。
 * 后端缺口未接时（unavailable transport）保持空态，不造伪数据；请求编排只在本 hook。
 */

export function useAgentData(args: {
  ports: AgentPorts
  declaration: AgentPanelDeclaration | null
}): { connected: boolean } {
  const declaration = args.declaration
  const transport = args.ports.transport
  const connected = !isUnavailableTransport(transport)

  const setSessionId = useAgentStore((state) => state.setSessionId)
  const setRun = useAgentStore((state) => state.setRun)
  const setModelId = useAgentStore((state) => state.setModelId)
  const setMessages = useAgentStore((state) => state.setMessages)
  const setApproval = useAgentStore((state) => state.setApproval)
  const setContext = useAgentStore((state) => state.setContext)
  const setCapabilities = useAgentStore((state) => state.setCapabilities)
  const setTrace = useAgentStore((state) => state.setTrace)
  const setModels = useAgentStore((state) => state.setModels)
  const setSkills = useAgentStore((state) => state.setSkills)
  const setSessions = useAgentStore((state) => state.setSessions)
  const setDataLoading = useAgentStore((state) => state.setDataLoading)
  const setDataError = useAgentStore((state) => state.setDataError)

  const declarationRef = useRef(declaration)
  declarationRef.current = declaration

  useEffect(() => {
    if (!connected || !declaration) return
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

    transport
      .listModels(declaration.scope, controller.signal)
      .then((list) => {
        if (cancelled) return
        setModels(list)
        const current = useAgentStore.getState().modelId
        if (list.length === 0) {
          if (current !== undefined) setModelId(undefined)
        } else if (current === undefined || !list.some((model) => model.id === current)) {
          setModelId(list[0]?.id)
        }
      })
      .catch(() => {
        // 公开模型目录失败 / 未登录：保持诚实空态（选择器显示不可用），不造候选。
        if (!cancelled && !controller.signal.aborted) setModels([])
      })
    transport
      .listSkills(declaration.scope, controller.signal)
      .then((list) => {
        if (!cancelled) setSkills(list)
      })
      .catch(() => {
        if (!cancelled && !controller.signal.aborted) setSkills([])
      })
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
      setDataLoading(false)
    }
  }, [
    connected,
    declaration,
    transport,
    setSessionId,
    setRun,
    setModelId,
    setMessages,
    setApproval,
    setContext,
    setCapabilities,
    setTrace,
    setModels,
    setSkills,
    setSessions,
    setDataLoading,
    setDataError,
  ])

  return { connected }
}
