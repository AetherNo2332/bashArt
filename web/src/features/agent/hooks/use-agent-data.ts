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
    setDataLoading(true)
    setDataError(null)

    transport
      .openSession(declaration)
      .then((snapshot) => {
        if (cancelled) return
        setSessionId(snapshot.sessionId)
        setMessages(snapshot.messages)
        setApproval(snapshot.approval)
        setContext(snapshot.context)
        setCapabilities(snapshot.capabilities)
        setTrace(snapshot.trace.stats, snapshot.trace.rows)
      })
      .catch(() => {
        if (!cancelled) setDataError('open-session')
      })

    transport
      .listModels(declaration.scope)
      .then(setModels)
      .catch(() => setModels([]))
    transport
      .listSkills(declaration.scope)
      .then(setSkills)
      .catch(() => setSkills([]))
    transport
      .listSessions(declaration.scope)
      .then(setSessions)
      .catch(() => setSessions([]))

    return () => {
      cancelled = true
      setDataLoading(false)
    }
  }, [
    connected,
    declaration,
    transport,
    setSessionId,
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
