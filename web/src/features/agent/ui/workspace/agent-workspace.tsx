import { useEffect, useRef, type ReactNode } from 'react'
import { useStore } from 'zustand'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import type { AgentConversationActions } from '../../hooks/use-agent-conversation'
import { isTerminalRunStatus } from '../../model/run-status'
import type { AgentStoreApi } from '../../model/store'
import type {
  AgentMessage,
  AgentPanelBindings,
  AgentPanelConfig,
  AgentRunStatus,
} from '../../model/types'
import { AgentApprovalCard } from '../agent-approval-card'
import { AgentComposer } from '../agent-composer'
import { AgentContextRing } from '../agent-context-ring'
import { AgentContextTrace } from '../agent-context-trace'
import { AgentControls } from '../agent-controls'
import { AgentMessageList } from '../agent-message-list'
import { AgentPanelSettings } from '../agent-panel-settings'
import { AgentSessionSidebar } from '../agent-session-sidebar'
import { AgentWelcome } from '../agent-welcome'

/**
 * 唯一工作区内核：被浮窗薄壳 `AgentPanel` 与整页薄壳 `AgentPage` 共同内嵌。
 * - 所有状态从注入 `store` 读取，零全局单例引用；
 * - 统一承载 chat / history / settings / trace 四视图、侧栏/抽屉、消息流、审批卡插槽、输入器与轨迹按需刷新；
 * - 轨迹刷新仅在 run 进入终态或主动进入 trace 视图时触发一次（禁止轮询）；
 * - 置顶按钮仅在传入 `onPinSession` 时渲染；权限/技能按真实能力门控。
 */

export interface AgentWorkspaceProps {
  store: AgentStoreApi
  conversation: AgentConversationActions
  config: AgentPanelConfig | null
  bindings: AgentPanelBindings
  status: 'declared' | 'undeclared' | 'unknown'
  layout: 'panel' | 'page'
  sidebarMode: 'inline' | 'drawer'
  /** 整页模式侧栏开关；浮窗模式仍由 activeView === 'history' 与 sidebarMode 派生。 */
  sidebarOpen?: boolean
  onCloseSidebar?: () => void
  headerSlot: ReactNode
  skillsEnabled?: boolean
  onOpenSkills?: () => void
  onSelectSession: (sessionId: string) => void
  onNewSession: () => void
  onRenameSession?: (sessionId: string, title: string) => void
  onArchiveSession?: (sessionId: string) => void
  onDeleteSession?: (sessionId: string) => void
  onPinSession?: (sessionId: string) => void
  /** 首发回执到达前的本地用户气泡占位（/agent/new）。 */
  pendingStartMessage?: AgentMessage | null
  /** 挂载时自动聚焦输入器。 */
  autoFocusComposer?: boolean
}

function loadErrorKey(code: string): MessageKey {
  if (code === 'session-not-found') return 'agent.page.notFound'
  if (code === 'session-forbidden') return 'agent.page.forbidden'
  return 'agent.page.loadFailed'
}

export function AgentWorkspace(props: AgentWorkspaceProps) {
  const t = useT()
  const { conversation, store } = props
  const context = useStore(store, (state) => state.context)
  const capabilities = useStore(store, (state) => state.capabilities)
  const models = useStore(store, (state) => state.models)
  const skills = useStore(store, (state) => state.skills)
  const sessions = useStore(store, (state) => state.sessions)
  const sessionId = useStore(store, (state) => state.sessionId)
  const traceStats = useStore(store, (state) => state.traceStats)
  const traceRows = useStore(store, (state) => state.traceRows)
  const dataLoading = useStore(store, (state) => state.dataLoading)
  const dataError = useStore(store, (state) => state.dataError)

  const skillsEnabled = props.skillsEnabled ?? true
  const showPermissions = capabilities.permissionModes.length > 0
  const undeclared = props.status !== 'declared'
  const showChat = conversation.activeView === 'chat' || conversation.activeView === 'history'

  const showInlineSidebar =
    props.layout === 'page'
      ? props.sidebarMode === 'inline' && props.sidebarOpen !== false
      : props.sidebarMode === 'inline'
  const showDrawerSidebar =
    props.layout === 'page'
      ? props.sidebarMode === 'drawer' && props.sidebarOpen === true
      : conversation.activeView === 'history' && props.sidebarMode === 'drawer'

  const prevRunStatusRef = useRef<AgentRunStatus | null>(conversation.runStatus)
  const completedTraceCountRef = useRef(0)
  const traceRefreshedKeyRef = useRef('')

  useEffect(() => {
    const prev = prevRunStatusRef.current
    prevRunStatusRef.current = conversation.runStatus
    if (
      conversation.runStatus !== null &&
      isTerminalRunStatus(conversation.runStatus) &&
      prev !== null &&
      !isTerminalRunStatus(prev) &&
      sessionId !== ''
    ) {
      completedTraceCountRef.current += 1
      traceRefreshedKeyRef.current = `${sessionId}:${completedTraceCountRef.current}`
      conversation.refreshTrace()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conversation.runStatus, sessionId])

  useEffect(() => {
    if (conversation.activeView !== 'trace' || sessionId === '') return
    const key = `${sessionId}:${completedTraceCountRef.current}`
    if (traceRefreshedKeyRef.current === key) return
    traceRefreshedKeyRef.current = key
    conversation.refreshTrace()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conversation.activeView, sessionId])

  const appendDraft = (text: string) => {
    conversation.setDraft(conversation.draft ? `${conversation.draft} ${text}` : text)
  }

  const hasUserOrError = conversation.messages.some(
    (message) => message.kind === 'user' || message.kind === 'error',
  )
  const displayMessages: readonly AgentMessage[] =
    props.pendingStartMessage && !hasUserOrError
      ? [props.pendingStartMessage, ...conversation.messages]
      : conversation.messages

  const showLoadErrorCard =
    dataError !== null &&
    sessionId === '' &&
    displayMessages.length === 0 &&
    (props.layout === 'page' ||
      dataError === 'session-not-found' ||
      dataError === 'session-forbidden')

  const sidebarProps = {
    sessions,
    activeSessionId: sessionId,
    onSelect: props.onSelectSession,
    onDelete: props.onDeleteSession ?? conversation.deleteSession,
    ...(props.onRenameSession ? { onRename: props.onRenameSession } : {}),
    ...(props.onArchiveSession ? { onArchive: props.onArchiveSession } : {}),
    ...(props.onPinSession ? { onPin: props.onPinSession } : {}),
    onNew: props.onNewSession,
  }

  const isPage = props.layout === 'page'

  return (
    <div className="relative flex min-h-0 min-w-0 flex-1">
      {showInlineSidebar ? (
        <aside
          data-agent-sidebar="inline"
          className={cn(
            'flex min-h-0 shrink-0 flex-col border-r border-line-subtle bg-raised',
            isPage ? 'w-64' : 'w-48',
          )}
        >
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
            skills={skillsEnabled ? skills : []}
            models={models}
            modelId={conversation.modelId}
            onModelChange={conversation.setModelId}
            onToggleSkill={conversation.toggleSkill}
            onBack={() => conversation.setActiveView('chat')}
            onOpenSkills={props.onOpenSkills ?? (() => undefined)}
            showSkills={skillsEnabled}
            showPermissions={showPermissions}
          />
        ) : conversation.activeView === 'trace' ? (
          <AgentContextTrace
            stats={traceStats}
            rows={traceRows}
            loading={conversation.traceLoading}
            onBack={() => conversation.setActiveView('chat')}
          />
        ) : showChat ? (
          <>
            {props.headerSlot}

            {undeclared ? (
              <div className="flex flex-1 flex-col items-center justify-center gap-2 px-6 py-8 text-center">
                <span className="text-ui font-medium text-fg">{t('agent.host.notConfigured')}</span>
                <span className="text-caption text-muted">{t('agent.gap.capabilities')}</span>
              </div>
            ) : (
              // 会话区是内容列里唯一可伸缩的滚动容器：欢迎区（min-h-full）与消息列都必须在它内部，
              // 否则欢迎区会撑满内容列高度，把 shrink-0 的输入器挤出 overflow-hidden 的底边。
              <div
                data-agent-conversation
                className="thin-scrollbar flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto"
              >
                {showLoadErrorCard ? (
                  <div
                    role="alert"
                    className="mx-auto flex min-h-full w-full max-w-[760px] flex-col items-center justify-center gap-3 px-6 py-8 text-center"
                  >
                    <span className="text-title font-medium text-fg">{t('agent.page.loadErrorTitle')}</span>
                    <span className="text-body text-muted">{t(loadErrorKey(dataError))}</span>
                    <Button variant="outline" size="sm" onClick={props.onNewSession}>
                      {t('agent.page.backToNew')}
                    </Button>
                  </div>
                ) : !conversation.connected && isPage ? (
                  <div
                    role="alert"
                    className="mx-auto flex min-h-full w-full max-w-[760px] flex-col items-center justify-center gap-2 px-6 py-8 text-center text-body text-danger"
                  >
                    {t('agent.page.unavailable')}
                  </div>
                ) : dataLoading && isPage && displayMessages.length === 0 ? (
                  <div className="mx-auto flex min-h-full w-full max-w-[760px] items-center justify-center px-6 py-8 text-body text-muted">
                    {t('agent.host.loading')}
                  </div>
                ) : displayMessages.length === 0 ? (
                  <div className={cn('flex min-h-full flex-col', isPage && 'mx-auto w-full max-w-[760px]')}>
                    <AgentWelcome
                      descriptionKey={props.config?.welcomeKey ?? 'agent.welcome.empty'}
                      onPick={appendDraft}
                      showFootnote={skillsEnabled}
                    />
                  </div>
                ) : (
                  <div className={cn(isPage && 'mx-auto w-full max-w-[760px]')}>
                    <AgentMessageList
                      messages={displayMessages}
                      expandedReasoning={conversation.expandedReasoning}
                      onToggleReasoning={conversation.toggleReasoning}
                      onRetryMessage={(message) => {
                        const retry = message.error?.retryText
                        if (retry !== undefined) {
                          conversation.setDraft(retry)
                          return
                        }
                        if (message.id.endsWith(':stream-error')) conversation.retryRun()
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
                  </div>
                )}
              </div>
            )}

            <AgentComposer
              conversation={conversation}
              config={props.config}
              models={models}
              skills={skillsEnabled ? skills : []}
              autoFocus={props.autoFocusComposer}
              innerClassName={isPage ? 'mx-auto w-full max-w-[760px]' : undefined}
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

      {showDrawerSidebar ? (
        <>
          {isPage ? (
            <button
              type="button"
              aria-label={t('agent.session.close')}
              onClick={props.onCloseSidebar ?? (() => conversation.setActiveView('chat'))}
              className="absolute inset-0 z-10 border-0 bg-overlay/40 p-0"
            />
          ) : null}
          <aside
            data-agent-sidebar="drawer"
            className={cn(
              'absolute bottom-0 left-0 top-0 flex w-[280px] flex-col border-r border-line-subtle bg-raised shadow-xl',
              isPage ? 'z-20' : 'z-10',
            )}
          >
            <AgentSessionSidebar
              {...sidebarProps}
              onClose={props.onCloseSidebar ?? (() => conversation.setActiveView('chat'))}
            />
          </aside>
        </>
      ) : null}
    </div>
  )
}
