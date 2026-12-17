import { Suspense, useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import type { AgentPanelDeclaration, AgentPorts } from '@/features/agent'
import { useFirstScreenReady } from '../first-screen'
import { AgentPanelHost } from '../routes/route-modules'

/**
 * agent 面板宿主装配：按声明（平台 / 画布）挂载懒加载宿主。
 * DEV 下 `?agentDemo=1` 可注入本地样式演示端口（`app/mock/agent-demo.ts`，纯 UI fixture，非后端合同）；
 * 生产构建与默认路径不带任何演示数据，宿主回退未接入端口。
 * 宿主 chunk 体积不小且不是首屏必需：等当前路由内容渲染完（first-screen）再挂载。
 */
export function AgentPanelMount({ declaration }: { declaration: AgentPanelDeclaration }) {
  const firstScreenReady = useFirstScreenReady()
  const [params] = useSearchParams()
  const demoRequested = import.meta.env.DEV && params.get('agentDemo') === '1'
  const [ports, setPorts] = useState<AgentPorts | undefined>(undefined)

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

  if (!firstScreenReady) return null
  if (demoRequested && !ports) return null

  return (
    <Suspense fallback={null}>
      <AgentPanelHost declaration={declaration} ports={ports} />
    </Suspense>
  )
}