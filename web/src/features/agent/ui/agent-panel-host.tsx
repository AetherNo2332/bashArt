import { useEffect } from 'react'
import { Sparkles } from 'lucide-react'
import { useT } from '@/i18n/react'
import { createUnavailableAgentPorts } from '../api/unavailable-ports'
import type { AgentPorts } from '../api/ports'
import { useAgentPanelConfig } from '../hooks/use-agent-panel-config'
import { useAgentData } from '../hooks/use-agent-data'
import { useAgentPanelSurface } from '../hooks/use-agent-panel-surface'
import { registerBuiltinAgentPanelAdapters } from '../model/adapters'
import type { AgentPanelAdapter } from '../model/adapters/types'
import { getAgentPanelAdapter } from '../model/adapters/registry'
import { registerBuiltinAgentPanelConfigs } from '../model/configs'
import { describeConfigStatus } from '../model/panel-config'
import { useAgentStore } from '../model/store'
import type { AgentPanelBindings, AgentPanelDeclaration } from '../model/types'
import { AgentPanel } from './agent-panel'

/**
 * 全局宿主：常驻装配层挂载；Ctrl/⌘+J 开合，账号切换关闭并清会话态。
 * 按页面声明解析静态 config 与适配器；未接入端口回退空实现，面板外壳仍可完整渲染。
 * 本域不反向 import 任何业务域；业务域经 app 注入 declaration / ports / bindings。
 */

export interface AgentPanelHostProps {
  declaration?: AgentPanelDeclaration | null
  ports?: AgentPorts
  bindings?: AgentPanelBindings
}

export function AgentPanelHost(props: AgentPanelHostProps) {
  const t = useT()
  const ports = props.ports ?? createUnavailableAgentPorts()
  const declaration = props.declaration ?? null
  const bindings = props.bindings ?? { extensions: [] }

  useEffect(() => {
    registerBuiltinAgentPanelConfigs()
    registerBuiltinAgentPanelAdapters()
  }, [])

  const surface = useAgentPanelSurface({ accountScope: ports.accountScope })
  useAgentData({ ports, declaration })

  const setDraft = useAgentStore((state) => state.setDraft)
  const setPrefill = useAgentStore((state) => state.setPrefill)

  // 业务页一次性投递草稿：落入草稿态后清空投递缓存。
  useEffect(() => {
    if (!bindings.prefill) return
    setDraft(bindings.prefill)
    setPrefill(bindings.prefill)
  }, [bindings.prefill, setDraft, setPrefill])

  const config = useAgentPanelConfig(declaration)

  const adapter: AgentPanelAdapter | null = config ? getAgentPanelAdapter(config.id) : null
  const status = declaration ? describeConfigStatus(declaration.configId) : 'unknown'

  return (
    <>
      {!surface.open ? (
        <button
          type="button"
          onClick={surface.toggle}
          aria-label={t('agent.host.launcher')}
          className="fixed bottom-4 right-4 z-panel-floating inline-flex h-control items-center gap-2 rounded-full bg-accent px-4 text-accent-fg shadow-lg transition-colors hover:bg-accent-hover"
        >
          <Sparkles className="size-4" />
          <span className="text-ui">{t('agent.host.launcher')}</span>
        </button>
      ) : null}
      <AgentPanel
        ports={ports}
        declaration={declaration}
        config={config}
        adapter={adapter}
        bindings={bindings}
        status={status}
        onClose={surface.close}
      />
    </>
  )
}
