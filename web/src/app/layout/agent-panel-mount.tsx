import { useCallback, useEffect, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import type { AgentPanelBindings, AgentPanelDeclaration, AgentPorts } from '@/features/agent'
import { AfterFirstScreen } from '../after-first-screen'
import { AgentPanelHost } from '../routes/route-modules'

/**
 * agent 面板宿主装配：按声明（平台 / 画布 / 短剧作品 / 短剧分集）挂载懒加载宿主。
 * DEV 下 `?agentDemo=1` 可注入本地样式演示端口（`app/mock/agent-demo.ts`，纯 UI fixture，非后端合同）；
 * 生产构建与默认路径不带任何演示数据，真实端口由 route-modules 的 AgentPanelHost 装配注入。
 * 宿主 chunk 体积不小且不是首屏必需：等当前路由内容渲染完（first-screen）再挂载。
 */
export function AgentPanelMount({
  declaration,
  bindings,
}: {
  declaration: AgentPanelDeclaration
  bindings?: AgentPanelBindings
}) {
  const [params] = useSearchParams()
  const navigate = useNavigate()
  const demoRequested = import.meta.env.DEV && params.get('agentDemo') === '1'
  const [ports, setPorts] = useState<AgentPorts | undefined>(undefined)
  const handleNavigate = useCallback(
    (to: string) => {
      navigate(to)
    },
    [navigate],
  )

  useEffect(() => {
    if (!demoRequested) {
      setPorts(undefined)
      return
    }
    let cancelled = false
    void import('../mock/agent-demo').then((module) => {
      if (!cancelled) setPorts(module.createAgentDemoPorts())
    })
    return () => {
      cancelled = true
    }
  }, [demoRequested])

  if (demoRequested && !ports) return null

  return (
    <AfterFirstScreen>
      <AgentPanelHost declaration={declaration} bindings={bindings} ports={ports} onNavigate={handleNavigate} />
    </AfterFirstScreen>
  )
}
