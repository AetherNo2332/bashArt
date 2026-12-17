import { useEffect, useMemo } from 'react'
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
import { registerBuiltinAgentPanelConfigs, platformPanelDeclaration } from '../model/configs'
import { describeConfigStatus } from '../model/panel-config'
import { useAgentStore } from '../model/store'
import type { AgentPanelBindings, AgentPanelDeclaration } from '../model/types'
import { AgentPanel } from './agent-panel'
import { cn } from '@/shared/ui/cn'

/**
 * 全局宿主：常驻装配层挂载；Ctrl/⌘+J 开合，账号切换关闭并清会话态。
 * 未收到 declaration 时回落内置 platform 声明；端口兜底实现用 useMemo 稳定引用。
 * 本域不反向 import 任何业务域；业务域经 app 注入 declaration / ports / bindings。
 */

export interface AgentPanelHostProps {
  declaration?: AgentPanelDeclaration | null
  ports?: AgentPorts
  bindings?: AgentPanelBindings
}

export function AgentPanelHost(props: AgentPanelHostProps) {
  const t = useT()
  const ports = useMemo(() => props.ports ?? createUnavailableAgentPorts(), [props.ports])
  const declaration = props.declaration ?? platformPanelDeclaration
  const bindings = props.bindings ?? { extensions: [] }

  useEffect(() => {
    registerBuiltinAgentPanelConfigs()
    registerBuiltinAgentPanelAdapters()
  }, [])

  const surface = useAgentPanelSurface({ accountScope: ports.accountScope })
  useAgentData({ ports, declaration })

  const setDraft = useAgentStore((state) => state.setDraft)
  const setPrefill = useAgentStore((state) => state.setPrefill)
  const approval = useAgentStore((state) => state.approval)

  // 业务页一次性投递草稿：落入草稿态后清空投递缓存。
  useEffect(() => {
    if (!bindings.prefill) return
    setDraft(bindings.prefill)
    setPrefill(bindings.prefill)
  }, [bindings.prefill, setDraft, setPrefill])

  const config = useAgentPanelConfig(declaration)

  const adapter: AgentPanelAdapter | null = config ? getAgentPanelAdapter(config.id) : null
  const status = describeConfigStatus(declaration.configId)
  const approvalPresent = approval !== null

  return (
    <>
      {!surface.open ? (
        <button
          type="button"
          onClick={surface.toggle}
          aria-label={t('agent.host.launcher')}
          title={approvalPresent ? t('agent.host.launcherApproval') : t('agent.host.launcher')}
          className="fixed bottom-4 right-4 z-panel-floating grid size-16 place-items-center rounded-full border-0 bg-transparent shadow-xl transition-transform duration-[var(--motion-dur-base)] ease-out-soft hover:scale-[1.035] active:scale-95"
        >
          <span aria-hidden className="absolute inset-3 rounded-full border border-line-subtle bg-raised/82 shadow-sm backdrop-blur-md" />
          <Sparkles className="relative z-10 size-6 text-fg" />
          <span
            className={cn(
              'absolute right-1.5 top-1.5 size-2.5 rounded-full border-2 border-raised',
              approvalPresent ? 'bg-warning ring-4 ring-warning/20' : 'bg-success',
            )}
            aria-hidden
          />
          {approvalPresent ? (
            <span className="absolute right-14 top-1 whitespace-nowrap rounded-full border border-line-subtle bg-raised/94 px-2 py-1 text-label font-semibold leading-none text-fg shadow-md">
              {t('agent.host.approvalBadge')}
            </span>
          ) : null}
          <span className="absolute -bottom-[17px] left-1/2 -translate-x-1/2 whitespace-nowrap rounded-full border border-line-subtle bg-raised/92 px-1.5 py-0.5 text-label font-semibold leading-none text-muted backdrop-blur">
            {t('agent.host.launcherShort')}
          </span>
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
