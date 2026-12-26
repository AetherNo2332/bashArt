import { useMemo, useState } from 'react'
import { useStore } from 'zustand'
import { useT } from '@/i18n/react'
import { effectiveSkillIds } from '@/lib/skill-prompt-budget'
import { cn } from '@/shared/ui/cn'
import type { AgentPorts } from '../api/ports'
import { useAgentConversation } from '../hooks/use-agent-conversation'
import { useDebugExport } from '../hooks/use-debug-export'
import { useAgentPanelLayout } from '../hooks/use-agent-panel-layout'
import { useAgentPanelStatus } from '../hooks/use-agent-panel-status'
import type { AgentPanelAdapter } from '../model/run-request/contract'
import { useAgentStore, type AgentStoreApi } from '../model/store'
import type { AgentPanelBindings, AgentPanelConfig, AgentPanelDeclaration } from '../model/types'
import { AgentPanelChrome } from './agent-panel-chrome'
import { AgentSkillLibraryModal } from './agent-skill-library-modal'
import { AgentWorkspace } from './workspace/agent-workspace'

/**
 * 浮窗薄壳：保留 floating / docked / compact 布局、拖拽与四向缩放手柄、
 * AgentPanelChrome 与技能库模态；对话 / 历史 / 设置 / 轨迹内核统一复用 AgentWorkspace。
 */

export interface AgentPanelProps {
  ports: AgentPorts
  declaration: AgentPanelDeclaration | null
  config: AgentPanelConfig | null
  adapter: AgentPanelAdapter | null
  bindings: AgentPanelBindings
  status: 'declared' | 'undeclared' | 'unknown'
  onClose: () => void
  /** app 注入的导航回调（技能库“去 /skills 管理”等）；feature 不直连 router。 */
  onNavigate?: (to: string) => void
  store?: AgentStoreApi
}

export function AgentPanel(props: AgentPanelProps) {
  const t = useT()
  const panelStore = props.store ?? useAgentStore
  const open = useStore(panelStore, (state) => state.open)
  const context = useStore(panelStore, (state) => state.context)
  const capabilities = useStore(panelStore, (state) => state.capabilities)
  const skills = useStore(panelStore, (state) => state.skills)

  const conversation = useAgentConversation({
    ports: props.ports,
    adapter: props.adapter,
    declaration: props.declaration,
    // 声明本身已带业务 scope（画布路由 = canvasId）；bindings.scopeId 作为业务页覆盖。
    scopeId: props.bindings.scopeId ?? props.declaration?.scope.id,
    selections: props.bindings.selections,
    store: panelStore,
  })
  const layout = useAgentPanelLayout({ docking: props.config?.docking ?? 'floating', store: panelStore })
  const status = useAgentPanelStatus(panelStore)
  const { exportJson } = useDebugExport()
  const [skillsOpen, setSkillsOpen] = useState(false)

  const historyAsDrawer = conversation.activeView === 'history' && !layout.sidebarInline
  const defaultSkills = useMemo(
    () => skills.filter((skill) => skill.locked || skill.source === 'default'),
    [skills],
  )
  const effectiveSkillCount = useMemo(
    () => effectiveSkillIds(defaultSkills, conversation.skillIds).length,
    [defaultSkills, conversation.skillIds],
  )

  // 默认 / 锁定技能始终自动生效：即使历史快照把它带回 skillIds，也不允许经 toggle 移除。
  const handleToggleSkill = (id: string) => {
    if (defaultSkills.some((skill) => skill.id === id)) return
    conversation.toggleSkill(id)
  }

  const rootStyle =
    layout.kind === 'floating'
      ? { left: layout.floating.left, top: layout.floating.top, width: layout.width, height: layout.height }
      : layout.kind === 'docked'
        ? { top: 0, right: 0, width: layout.width, height: '100dvh' as const }
        : { left: 0, top: 8, width: '100%', height: 'calc(100dvh - 8px)' as const }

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

  const handleNewSession = () => {
    conversation.resetConversation()
    conversation.setActiveView('chat')
  }

  const handleSelectSession = (targetSessionId: string) => {
    conversation.switchSession(targetSessionId)
    if (historyAsDrawer) conversation.setActiveView('chat')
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

      <AgentWorkspace
        store={panelStore}
        conversation={conversation}
        config={props.config}
        bindings={props.bindings}
        status={props.status}
        layout="panel"
        sidebarMode={layout.sidebarInline ? 'inline' : 'drawer'}
        onOpenSkills={() => setSkillsOpen(true)}
        onNavigate={props.onNavigate}
        onSelectSession={handleSelectSession}
        onNewSession={handleNewSession}
        onRenameSession={conversation.renameSession}
        onArchiveSession={conversation.archiveSession}
        onDeleteSession={conversation.deleteSession}
        headerSlot={
          <AgentPanelChrome
            titleKey={props.config?.titleKey ?? 'agent.host.launcher'}
            activeView={conversation.activeView === 'history' && !historyAsDrawer ? 'chat' : conversation.activeView}
            layoutKind={layout.kind}
            dockMode={layout.dockMode}
            docking={props.config?.docking ?? 'floating'}
            skillsDisabled={skills.length === 0}
            skillsOpen={skillsOpen}
            selectedSkillCount={effectiveSkillCount}
            traceDisabled={!context.measured}
            statusLabelKey={status.labelKey}
            statusTone={status.tone}
            onTitlePointerDown={layout.onTitlePointerDown}
            onClose={props.onClose}
            onNavigate={conversation.setActiveView}
            onOpenSkills={() => setSkillsOpen(true)}
            onNew={handleNewSession}
            onReset={conversation.resetConversation}
            onExport={handleExport}
            onToggleDock={() => layout.setDockMode(layout.dockMode === 'docked' ? 'floating' : 'docked')}
          />
        }
      />

      <AgentSkillLibraryModal
        open={skillsOpen}
        onClose={() => setSkillsOpen(false)}
        store={panelStore}
        onToggleSkill={handleToggleSkill}
        onNavigate={props.onNavigate}
      />
    </aside>
  )
}
