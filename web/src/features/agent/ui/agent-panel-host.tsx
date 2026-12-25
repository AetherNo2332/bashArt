import { useEffect, useMemo } from 'react'
import { useStore } from 'zustand'
import { createUnavailableAgentPorts } from '../api/unavailable-ports'
import type { AgentPorts } from '../api/ports'
import { useAgentPanelConfig } from '../hooks/use-agent-panel-config'
import { useAgentData } from '../hooks/use-agent-data'
import { useAgentPanelSurface } from '../hooks/use-agent-panel-surface'
import { registerBuiltinAgentPanelAdapters } from '../model/run-request'
import type { AgentPanelAdapter } from '../model/run-request/contract'
import { getAgentPanelAdapter } from '../model/run-request/registry'
import { registerBuiltinAgentPanelConfigs, platformPanelDeclaration } from '../model/configs'
import { describeConfigStatus } from '../model/panel-config'
import { useAgentStore, type AgentStoreApi } from '../model/store'
import type { AgentPanelBindings, AgentPanelDeclaration } from '../model/types'
import { AgentPanel } from './agent-panel'

/**
 * 全局宿主：常驻装配层挂载；Ctrl/⌘+J 开合，账号切换关闭并清会话态。
 * 未收到 declaration 时回落内置 platform 声明；端口兜底实现用 useMemo 稳定引用。
 * 本域不反向 import 任何业务域；业务域经 app 注入 declaration / ports / bindings。
 */

export interface AgentPanelHostProps {
  declaration?: AgentPanelDeclaration | null
  ports?: AgentPorts
  bindings?: AgentPanelBindings
  /** app 注入的导航回调（技能库“去 /skills 管理”等）；feature 不直连 router。 */
  onNavigate?: (to: string) => void
  store?: AgentStoreApi
}

export function AgentPanelHost(props: AgentPanelHostProps) {
  const panelStore = props.store ?? useAgentStore
  const ports = useMemo(() => props.ports ?? createUnavailableAgentPorts(), [props.ports])
  const declaration = props.declaration ?? platformPanelDeclaration
  const bindings = props.bindings ?? { extensions: [] }

  useEffect(() => {
    registerBuiltinAgentPanelConfigs()
    registerBuiltinAgentPanelAdapters()
  }, [])

  const surface = useAgentPanelSurface({ accountScope: ports.accountScope, store: panelStore })
  useAgentData({ ports, declaration, store: panelStore })

  const setDraft = useStore(panelStore, (state) => state.setDraft)
  const setPrefill = useStore(panelStore, (state) => state.setPrefill)

  // 业务页一次性投递草稿：落入草稿态后清空投递缓存。
  useEffect(() => {
    if (!bindings.prefill) return
    setDraft(bindings.prefill)
    setPrefill(bindings.prefill)
  }, [bindings.prefill, setDraft, setPrefill])

  const config = useAgentPanelConfig(declaration, panelStore)

  const adapter: AgentPanelAdapter | null = config ? getAgentPanelAdapter(config.id) : null
  const status = describeConfigStatus(declaration.configId)

  return (
    <AgentPanel
      ports={ports}
      declaration={declaration}
      config={config}
      adapter={adapter}
      bindings={bindings}
      status={status}
      onClose={surface.close}
      onNavigate={props.onNavigate}
      store={panelStore}
    />
  )
}
