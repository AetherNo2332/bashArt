import { useState } from 'react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import type { AgentPorts } from '../api/ports'
import { useAgentConversation } from '../hooks/use-agent-conversation'
import { useDebugExport } from '../hooks/use-debug-export'
import { useAgentPanelLayout } from '../hooks/use-agent-panel-layout'
import type { AgentPanelAdapter } from '../model/adapters/types'
import { useAgentStore } from '../model/store'
import type { AgentPanelBindings, AgentPanelConfig, AgentPanelDeclaration } from '../model/types'
import { AgentApprovalCard } from './agent-approval-card'
import { AgentComposer } from './agent-composer'
import { AgentContextRing } from './agent-context-ring'
import { AgentContextTrace } from './agent-context-trace'
import { AgentControls } from './agent-controls'
import { AgentMessageList } from './agent-message-list'
import { AgentPanelChrome } from './agent-panel-chrome'
import { AgentPanelSettings } from './agent-panel-settings'
import { AgentQuestionBar } from './agent-question-bar'
import { AgentSceneCapsules } from './agent-scene-capsules'
import { AgentSessionSidebar } from './agent-session-sidebar'
import { AgentSkillLibraryModal } from './agent-skill-library-modal'

/**
 * 唯一完整面板：头部工具栏 + 视图（对话 / 历史 / 设置 / 轨迹）+ 审批卡 + 控件 + 输入器。
 * 全应用只此一份消息列表 / 输入器 / 历史 / 队列；域差异走 config 声明与适配器端口。
 */

export interface AgentPanelProps {
  ports: AgentPorts
  declaration: AgentPanelDeclaration | null
  config: AgentPanelConfig | null
  adapter: AgentPanelAdapter | null
  bindings: AgentPanelBindings
  status: 'declared' | 'undeclared' | 'unknown'
  onClose: () => void
}

export function AgentPanel(props: AgentPanelProps) {
  const t = useT()
  const open = useAgentStore((state) => state.open)
  const context = useAgentStore((state) => state.context)
  const capabilities = useAgentStore((state) => state.capabilities)
  const models = useAgentStore((state) => state.models)
  const skills = useAgentStore((state) => state.skills)
  const sessions = useAgentStore((state) => state.sessions)

  const conversation = useAgentConversation({
    ports: props.ports,
    adapter: props.adapter,
    scopeId: props.bindings.scopeId,
  })
  const layout = useAgentPanelLayout({ docking: props.config?.docking ?? 'floating' })
  const { exportJson } = useDebugExport()
  const [skillsOpen, setSkillsOpen] = useState(false)

  const undeclared = props.status !== 'declared'
  const sidebarInline = layout.sidebarInline && conversation.activeView === 'chat'

  const rootStyle =
    layout.kind === 'floating'
      ? { width: layout.width, left: layout.floating.left, top: layout.floating.top }
      : layout.kind === 'docked'
        ? { width: layout.width }
        : { width: '100%' }

  const appendDraft = (text: string) => {
    conversation.setDraft(conversation.draft ? `${conversation.draft} ${text}` : text)
  }

  const handleExport = () => {
    exportJson({
      messages: conversation.messages,
      queue: conversation.queue,
      approval: conversation.approval,
      context,
      capabilities,
      exportedAt: Date.now(),
    })
  }

  return (
    <aside
      data-agent-panel
      data-agent-open={open}
      data-agent-docked={layout.kind === 'docked'}
      data-agent-compact={layout.compact}
      inert={!open}
      aria-hidden={!open}
      className={cn(
        'fixed flex flex-col border border-line bg-raised shadow-xl',
        layout.kind === 'compact' && 'inset-0 z-panel-floating',
        layout.kind === 'docked' && 'right-0 top-0 z-panel-floating h-dvh',
        layout.kind === 'floating' && 'z-panel-floating',
      )}
      style={rootStyle}
    >
      <AgentPanelChrome
        titleKey={props.config?.titleKey ?? 'agent.host.launcher'}
        activeView={conversation.activeView}
        layoutKind={layout.kind}
        skillsDisabled={skills.length === 0}
        traceDisabled={!context.measured}
        onTitlePointerDown={layout.onTitlePointerDown}
        onClose={props.onClose}
        onNavigate={conversation.setActiveView}
        onOpenSkills={() => setSkillsOpen(true)}
        onNew={() => {
          conversation.resetConversation()
          conversation.setActiveView('chat')
        }}
        onReset={conversation.resetConversation}
        onExport={handleExport}
      />

      {undeclared ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 px-6 py-8 text-center">
          <span className="text-ui font-medium text-fg">{t('agent.host.notConfigured')}</span>
          <span className="text-caption text-muted">{t('agent.gap.capabilities')}</span>
        </div>
      ) : (
        <div className="flex min-h-0 flex-1">
          {sidebarInline ? (
            <aside className="w-60 shrink-0 border-r border-line-subtle">
              <AgentSessionSidebar
                sessions={sessions}
                onSelect={() => undefined}
                onDelete={() => undefined}
              />
            </aside>
          ) : null}

          <div className="flex min-w-0 flex-1 flex-col">
            {conversation.activeView === 'chat' ? (
              <>
                <AgentSceneCapsules onPick={appendDraft} />
                <AgentMessageList
                  messages={conversation.messages}
                  expandedReasoning={conversation.expandedReasoning}
                  onToggleReasoning={conversation.toggleReasoning}
                  onRetryMessage={(message) => conversation.setDraft(message.text)}
                  connected={conversation.connected}
                />
                <AgentQuestionBar options={[]} onPick={appendDraft} />
              </>
            ) : null}

            {conversation.activeView === 'history' ? (
              <AgentSessionSidebar
                sessions={sessions}
                onSelect={() => undefined}
                onDelete={() => undefined}
              />
            ) : null}

            {conversation.activeView === 'settings' ? (
              <AgentPanelSettings
                config={props.config}
                capabilities={capabilities}
                bindings={props.bindings}
                sendMode={conversation.sendMode}
                onSendModeChange={conversation.setSendMode}
                reasoningLevel={conversation.reasoningLevel}
                onReasoningChange={conversation.setReasoningLevel}
                permissionMode={conversation.permissionMode}
                onPermissionChange={conversation.setPermissionMode}
              />
            ) : null}

            {conversation.activeView === 'trace' ? <AgentContextTrace /> : null}
          </div>
        </div>
      )}

      {conversation.approval ? (
        <AgentApprovalCard
          approval={conversation.approval}
          connected={conversation.connected}
          onDecide={conversation.decideApproval}
        />
      ) : null}

      {!undeclared ? (
        <div className="flex justify-end px-3 pt-1">
          <AgentContextRing usage={context} />
        </div>
      ) : null}

      {!undeclared && conversation.activeView === 'chat' ? (
        <AgentControls
          config={props.config}
          capabilities={capabilities}
          models={models}
          skills={skills}
          modelId={conversation.modelId}
          reasoningLevel={conversation.reasoningLevel}
          permissionMode={conversation.permissionMode}
          skillIds={conversation.skillIds}
          onModelChange={conversation.setModelId}
          onReasoningChange={conversation.setReasoningLevel}
          onPermissionChange={conversation.setPermissionMode}
          onToggleSkill={conversation.toggleSkill}
        />
      ) : null}

      <AgentComposer
        conversation={conversation}
        config={props.config}
        models={models}
        skills={skills}
      />

      <AgentSkillLibraryModal open={skillsOpen} onClose={() => setSkillsOpen(false)} />
    </aside>
  )
}
