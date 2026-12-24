import { useState } from 'react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import type { AgentPorts } from '../api/ports'
import { useAgentConversation } from '../hooks/use-agent-conversation'
import { useDebugExport } from '../hooks/use-debug-export'
import { useAgentPanelLayout } from '../hooks/use-agent-panel-layout'
import { useAgentPanelStatus } from '../hooks/use-agent-panel-status'
import type { AgentPanelAdapter } from '../model/run-request/contract'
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
import { AgentSessionSidebar } from './agent-session-sidebar'
import { AgentSkillLibraryModal } from './agent-skill-library-modal'
import { AgentWelcome } from './agent-welcome'

/**
 * 唯一完整面板：按视图切换内容（对话 / 历史抽屉 / 设置 / 轨迹）。
 * 结构对齐老 `agent-panel.tsx`：
 * - 外层 `.canvas-agent-session-layout`：内联侧栏 + 内容列 + 历史抽屉；
 * - 头部工具栏与输入器属于对话视图；设置 / 轨迹各自带返回头部（不叠加大头部）；
 * - 审批卡位于会话滚动区内（消息列尾部），随消息滚动；
 * - 模型 / 推理 / 权限控件与上下文用量环嵌在输入器工具栏（左组 / 提交钮左侧）；
 * - 历史视图：足够宽时侧栏内联常驻，窄时抽屉覆盖在对话之上。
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
  const sessionId = useAgentStore((state) => state.sessionId)

  const conversation = useAgentConversation({
    ports: props.ports,
    adapter: props.adapter,
    declaration: props.declaration,
    // 声明本身已带业务 scope（画布路由 = canvasId）；bindings.scopeId 作为业务页覆盖。
    scopeId: props.bindings.scopeId ?? props.declaration?.scope.id,
  })
  const layout = useAgentPanelLayout({ docking: props.config?.docking ?? 'floating' })
  const status = useAgentPanelStatus()
  const { exportJson } = useDebugExport()
  const [skillsOpen, setSkillsOpen] = useState(false)

  const undeclared = props.status !== 'declared'
  const historyAsDrawer = conversation.activeView === 'history' && !layout.sidebarInline
  const showChat = conversation.activeView === 'chat' || conversation.activeView === 'history'

  const rootStyle =
    layout.kind === 'floating'
      ? { left: layout.floating.left, top: layout.floating.top, width: layout.width, height: layout.height }
      : layout.kind === 'docked'
        ? { top: 0, right: 0, width: layout.width, height: '100dvh' as const }
        : { left: 0, top: 8, width: '100%', height: 'calc(100dvh - 8px)' as const }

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

  const sidebarProps = {
    sessions,
    activeSessionId: sessionId,
    onSelect: () => undefined,
    onDelete: (targetSessionId: string) => conversation.deleteSession(targetSessionId),
    onPin: () => undefined,
    onNew: () => {
      conversation.resetConversation()
      conversation.setActiveView('chat')
    },
  }

  return (
    <aside
      data-agent-panel
      data-agent-open={open}
      data-agent-docked={layout.kind === 'docked'}
      data-agent-compact={layout.compact}
      inert={!open}
      aria-hidden={!open}
      onPointerDown={layout.onResizePointerDown}
      className={cn(
        'fixed isolate flex min-h-0 min-w-0 flex-col overflow-hidden bg-raised overscroll-contain [container-type:inline-size]',
        'transition-[opacity,transform] duration-[var(--motion-dur-slow)] ease-out-soft',
        layout.kind === 'compact' && 'inset-x-0 z-panel-floating border border-line-subtle rounded-b-none',
        layout.kind === 'docked' && 'right-0 top-0 z-panel-floating h-dvh border-0 border-l border-line-subtle rounded-l-lg shadow-none',
        layout.kind === 'floating' && 'z-panel-floating border border-line-subtle rounded-lg shadow-xl',
        open ? 'animate-agent-panel-in translate-y-0 opacity-100' : 'pointer-events-none translate-y-3 opacity-0',
      )}
      style={rootStyle}
    >
      {layout.kind === 'docked' ? (
        <div
          data-agent-resize="dock"
          role="separator"
          tabIndex={0}
          aria-orientation="vertical"
          aria-label={t('agent.header.dock')}
          className="absolute bottom-0 left-0 top-0 w-1.5 cursor-col-resize"
        />
      ) : null}
      {layout.kind === 'floating' ? (
        <>
          <div data-agent-resize="north" className="absolute inset-x-5 top-0 h-2 cursor-n-resize" />
          <div data-agent-resize="west" className="absolute inset-y-5 left-0 w-2 cursor-w-resize" />
          <div data-agent-resize="northwest" className="absolute left-2 top-2 grid size-5 place-items-center rounded-md opacity-60 cursor-nw-resize" />
        </>
      ) : null}

      <div className="relative flex min-h-0 min-w-0 flex-1">
        {layout.sidebarInline ? (
          <aside className="flex min-h-0 w-48 shrink-0 flex-col border-r border-line-subtle">
            <AgentSessionSidebar {...sidebarProps} />
          </aside>
        ) : null}

        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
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
              skillIds={conversation.skillIds}
              skills={skills}
              models={models}
              modelId={conversation.modelId}
              onModelChange={conversation.setModelId}
              onToggleSkill={conversation.toggleSkill}
              onBack={() => conversation.setActiveView('chat')}
              onOpenSkills={() => setSkillsOpen(true)}
            />
          ) : conversation.activeView === 'trace' ? (
            <AgentContextTrace onBack={() => conversation.setActiveView('chat')} />
          ) : showChat ? (
            <>
              <AgentPanelChrome
                titleKey={props.config?.titleKey ?? 'agent.host.launcher'}
                activeView={conversation.activeView === 'history' && !historyAsDrawer ? 'chat' : conversation.activeView}
                layoutKind={layout.kind}
                dockMode={layout.dockMode}
                docking={props.config?.docking ?? 'floating'}
                skillsDisabled={skills.length === 0}
                skillsOpen={skillsOpen}
                selectedSkillCount={conversation.skillIds.length}
                traceDisabled={!context.measured}
                statusLabelKey={status.labelKey}
                statusTone={status.tone}
                onTitlePointerDown={layout.onTitlePointerDown}
                onClose={props.onClose}
                onNavigate={conversation.setActiveView}
                onOpenSkills={() => setSkillsOpen(true)}
                onNew={sidebarProps.onNew}
                onReset={conversation.resetConversation}
                onExport={handleExport}
                onToggleDock={() => layout.setDockMode(layout.dockMode === 'docked' ? 'floating' : 'docked')}
              />

              {undeclared ? (
                <div className="flex flex-1 flex-col items-center justify-center gap-2 px-6 py-8 text-center">
                  <span className="text-ui font-medium text-fg">{t('agent.host.notConfigured')}</span>
                  <span className="text-caption text-muted">{t('agent.gap.capabilities')}</span>
                </div>
              ) : (
                // 会话区是内容列里唯一可伸缩的滚动容器：欢迎区（min-h-full）与消息列都必须在它内部，
                // 否则欢迎区会撑满内容列高度，把 shrink-0 的输入器挤出 overflow-hidden 的面板底边。
                <div
                  data-agent-conversation
                  className="flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto"
                >
                  {conversation.messages.length === 0 ? (
                    <AgentWelcome descriptionKey={props.config?.welcomeKey ?? 'agent.welcome.empty'} onPick={appendDraft} />
                  ) : (
                    <AgentMessageList
                      messages={conversation.messages}
                      expandedReasoning={conversation.expandedReasoning}
                      onToggleReasoning={conversation.toggleReasoning}
                      onRetryMessage={(message) => {
                        const retry = message.error?.retryText
                        if (retry !== undefined) conversation.setDraft(retry)
                      }}
                      connected={conversation.connected}
                      onPickOption={appendDraft}
                      footer={
                        conversation.approval ? (
                          <AgentApprovalCard
                            key={conversation.approval.approvalId}
                            approval={conversation.approval}
                            connected={conversation.connected}
                            submitting={conversation.approvalSubmitting}
                            onDecide={conversation.decideApproval}
                          />
                        ) : undefined
                      }
                    />
                  )}
                </div>
              )}

              <AgentComposer
                conversation={conversation}
                config={props.config}
                models={models}
                skills={skills}
                controls={
                  <AgentControls
                    config={props.config}
                    capabilities={capabilities}
                    models={models}
                    modelId={conversation.modelId}
                    reasoningLevel={conversation.reasoningLevel}
                    permissionMode={conversation.permissionMode}
                    onModelChange={conversation.setModelId}
                    onReasoningChange={conversation.setReasoningLevel}
                    onPermissionChange={conversation.setPermissionMode}
                  />
                }
                submitAccessory={
                  <AgentContextRing usage={context} onOpenTrace={() => conversation.setActiveView('trace')} />
                }
              />
            </>
          ) : null}
        </div>

        {historyAsDrawer ? (
          <aside className="absolute bottom-0 left-0 top-0 z-10 flex w-[280px] flex-col border-r border-line-subtle bg-raised shadow-xl">
            <AgentSessionSidebar {...sidebarProps} onClose={() => conversation.setActiveView('chat')} />
          </aside>
        ) : null}
      </div>

      <AgentSkillLibraryModal open={skillsOpen} onClose={() => setSkillsOpen(false)} />
    </aside>
  )
}
