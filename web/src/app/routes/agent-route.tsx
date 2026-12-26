import { Suspense, useCallback, useMemo } from 'react'
import { useLocation, useNavigate, useParams } from 'react-router-dom'
import type { AgentPageStart } from '@/features/agent'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { useIdentitySession } from '../providers/identity-session'
import { parseAgentStartState } from './agent-start-state'
import { AgentPageHost } from './route-modules'

/**
 * 独立整页 Agent 路由（/agent、/agent/new、/agent/:sessionId）。
 * 关键不变量：不以 sessionId 作为 React key 挂载 AgentPageHost，
 * 确保 /agent/new 首发拿到回执 replace 到 /agent/:sid 时同一实例存活、SSE 流式不中断。
 */
export function AgentRoute() {
  const params = useParams<{ sessionId?: string }>()
  const location = useLocation()
  const navigate = useNavigate()
  const { profile } = useIdentitySession()
  const accountScope = profile?.user_id ?? ''

  const rawSessionId = params.sessionId
  const isNew = !rawSessionId || rawSessionId === 'new'
  const sessionId = isNew ? undefined : rawSessionId

  const start = useMemo<AgentPageStart | null>(() => {
    if (!isNew) return null
    const parsed = parseAgentStartState(location.state, accountScope)
    if (!parsed) return null
    return {
      prompt: parsed.prompt,
      idempotencyKey: parsed.idempotencyKey,
      ...(parsed.modelId !== undefined ? { modelId: parsed.modelId } : {}),
      ...(parsed.reasoningLevel !== undefined ? { reasoningLevel: parsed.reasoningLevel } : {}),
    }
  }, [isNew, location.state, accountScope])

  const handleSessionCreated = useCallback(
    (sid: string) => {
      navigate(`/agent/${encodeURIComponent(sid)}`, { replace: true })
    },
    [navigate],
  )

  const handleSelectSession = useCallback(
    (sid: string) => {
      navigate(`/agent/${encodeURIComponent(sid)}`)
    },
    [navigate],
  )

  const handleNewSession = useCallback(() => {
    navigate('/agent/new')
  }, [navigate])

  const handleExitHome = useCallback(() => {
    navigate('/')
  }, [navigate])

  const handleNavigate = useCallback(
    (to: string) => {
      navigate(to)
    },
    [navigate],
  )

  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <AgentPageHost
        sessionId={sessionId}
        start={start}
        onSessionCreated={handleSessionCreated}
        onSelectSession={handleSelectSession}
        onNewSession={handleNewSession}
        onExitHome={handleExitHome}
        onNavigate={handleNavigate}
      />
    </Suspense>
  )
}
