import { useEffect, useMemo, useState } from 'react'
import { useStore } from 'zustand'
import { effectiveSkillIds } from '@/lib/skill-prompt-budget'
import { useDevice } from '@/shared/device/device-context'
import type { AgentConversationActions } from '../hooks/use-agent-conversation'
import { useAgentPanelStatus } from '../hooks/use-agent-panel-status'
import type { AgentStoreApi } from '../model/store'
import type { AgentMediaTaskPort } from '../api/ports'
import type {
  AgentMessage,
  AgentPanelBindings,
  AgentPanelConfig,
} from '../model/types'
import { AgentPageHeader } from './agent-page-header'
import { AgentWorkspace } from './workspace/agent-workspace'

/** 宽屏内联侧栏阈值；窄屏折叠为覆盖抽屉。 */
const INLINE_SIDEBAR_BREAKPOINT = 960

export interface AgentPageProps {
  store: AgentStoreApi
  conversation: AgentConversationActions
  config: AgentPanelConfig | null
  bindings: AgentPanelBindings
  mediaTasks?: AgentMediaTaskPort
  status: 'declared' | 'undeclared' | 'unknown'
  pendingStartMessage?: AgentMessage | null
  autoFocusComposer?: boolean
  onSelectSession: (sessionId: string) => void
  onNewSession: () => void
  skillsOpen?: boolean
  onOpenSkills?: () => void
  /** app 注入的导航回调（技能库“去 /skills 管理”等）；feature 不直连 router。 */
  onNavigate?: (to: string) => void
}

/**
 * 整页薄壳：占满 AppTopNav 下方固定视口工作区，宽屏常驻可折叠侧栏、窄屏抽屉；
 * 对话 / 历史 / 设置 / 轨迹内核统一复用 AgentWorkspace。
 */
export function AgentPage(props: AgentPageProps) {
  const device = useDevice()
  const [viewportWidth, setViewportWidth] = useState(() => device.viewport.size().width)
  const sidebarMode: 'inline' | 'drawer' =
    viewportWidth === 0 || viewportWidth >= INLINE_SIDEBAR_BREAKPOINT ? 'inline' : 'drawer'
  const [sidebarOpen, setSidebarOpen] = useState(() => sidebarMode === 'inline')

  useEffect(() => {
    const update = () => setViewportWidth(device.viewport.size().width)
    update()
    return device.viewport.subscribeResize(update)
  }, [device])

  useEffect(() => {
    setSidebarOpen(sidebarMode === 'inline')
  }, [sidebarMode])

  const status = useAgentPanelStatus(props.store)
  const context = useStore(props.store, (state) => state.context)
  const sessionId = useStore(props.store, (state) => state.sessionId)
  const sessionTitle = useStore(props.store, (state) =>
    state.sessions.find((session) => session.sessionId === state.sessionId)?.title,
  )
  const skills = useStore(props.store, (state) => state.skills)
  const traceDisabled = !context.measured && sessionId === ''
  const defaultSkills = useMemo(
    () => skills.filter((skill) => skill.locked || skill.source === 'default'),
    [skills],
  )
  const effectiveSkillCount = useMemo(
    () => effectiveSkillIds(defaultSkills, props.conversation.skillIds).length,
    [defaultSkills, props.conversation.skillIds],
  )

  const handleSelectSession = (targetSessionId: string) => {
    props.onSelectSession(targetSessionId)
    if (sidebarMode === 'drawer') setSidebarOpen(false)
  }

  const handleNewSession = () => {
    props.onNewSession()
    if (sidebarMode === 'drawer') setSidebarOpen(false)
  }

  return (
    <div
      data-agent-page
      className="flex h-full min-h-0 w-full flex-col overflow-hidden bg-app text-fg"
    >
      <AgentWorkspace
        store={props.store}
        conversation={props.conversation}
        config={props.config}
        bindings={props.bindings}
        mediaTasks={props.mediaTasks}
        status={props.status}
        layout="page"
        sidebarMode={sidebarMode}
        sidebarOpen={sidebarOpen}
        onCloseSidebar={() => setSidebarOpen(false)}
        onOpenSkills={props.onOpenSkills}
        onNavigate={props.onNavigate}
        pendingStartMessage={props.pendingStartMessage}
        autoFocusComposer={props.autoFocusComposer}
        onSelectSession={handleSelectSession}
        onNewSession={handleNewSession}
        onRenameSession={props.conversation.renameSession}
        onArchiveSession={props.conversation.archiveSession}
        onDeleteSession={props.conversation.deleteSession}
        headerSlot={
          <AgentPageHeader
            titleKey={props.config?.titleKey ?? 'agent.host.launcher'}
            activeView={props.conversation.activeView}
            sidebarOpen={sidebarOpen}
            sessionTitle={sessionTitle}
            statusLabelKey={status.status === 'completed' ? null : status.labelKey}
            statusTone={status.tone}
            traceDisabled={traceDisabled}
            skillsDisabled={skills.length === 0}
            skillsOpen={props.skillsOpen}
            selectedSkillCount={effectiveSkillCount}
            onOpenSkills={props.onOpenSkills}
            onToggleSidebar={() => setSidebarOpen((current) => !current)}
            onNavigate={props.conversation.setActiveView}
          />
        }
      />
    </div>
  )
}
