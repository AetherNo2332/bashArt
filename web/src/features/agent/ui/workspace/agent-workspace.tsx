import { useAgentMediaScroll } from '../../hooks/use-agent-media-scroll'
import { useEffect, useRef, type ReactNode } from 'react'
import { useStore } from 'zustand'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import type { AgentConversationActions } from '../../hooks/use-agent-conversation'
import type { AgentStoreApi } from '../../model/store'
import type { AgentMediaTaskPort } from '../../api/ports'
import type {
  AgentMessage,
  AgentPanelBindings,
  AgentPanelConfig,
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
  onOpenSkills?: () => void
  /** app 注入的导航回调（技能库“去 /skills 管理”等）；feature 不直连 router。 */
  onNavigate?: (to: string) => void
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
  mediaTasks?: AgentMediaTaskPort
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

  const showPermissions = capabilities.permissionModes.length > 0
  const undeclared = props.status !== 'declared'
  const showChat = conversation.activeView === 'chat' || conversation.activeView === 'history'

  // 默认 / 锁定技能始终自动生效：设置页只对可自选技能外抛 toggle。
  const handleToggleSkill = (id: string) => {
    if (skills.some((skill) => skill.id === id && (skill.locked || skill.source === 'default'))) return
    conversation.toggleSkill(id)
  }

  const inlineOpen = props.sidebarOpen !== false
  const renderPageInlineSidebar = props.layout === 'page' && props.sidebarMode === 'inline'
  const showInlineSidebar = renderPageInlineSidebar || (props.layout !== 'page' && props.sidebarMode === 'inline')
  const showDrawerSidebar =
    props.layout === 'page'
      ? props.sidebarMode === 'drawer' && props.sidebarOpen === true
      : conversation.activeView === 'history' && props.sidebarMode === 'drawer'

  const traceRefreshedKeyRef = useRef('')

  useEffect(() => {
    if (conversation.activeView !== 'trace' || sessionId === '') return
    const key = `${sessionId}:${conversation.runId ?? ''}:${conversation.runStatus ?? ''}`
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

  const conversationScrollRef = useRef<HTMLDivElement>(null)
  const lastDisplayMessage = displayMessages[displayMessages.length - 1]
  const lastMessageKey = lastDisplayMessage ? (lastDisplayMessage.clientKey ?? lastDisplayMessage.id) : ''
  const lastMessageKind = lastDisplayMessage?.kind ?? ''
  const lastMessageTextLen = lastDisplayMessage?.text.length ?? 0
  const lastMessageToolCount = lastDisplayMessage?.toolCalls.length ?? 0
  const lastMessageStreaming = lastDisplayMessage?.streaming === true
  const trackScroll = useAgentMediaScroll(conversationScrollRef, displayMessages.length > 0, sessionId)
  const prevScrollAnchorRef = useRef('')
  const prevStreamingRef = useRef(false)

  // 新用户消息发出时平滑滚到底；流式输出及终态收尾时仅当用户接近底部才跟随，避免抢滚动条或遮挡末行。
  useEffect(() => {
    const el = conversationScrollRef.current
    if (!el || displayMessages.length === 0) {
      prevScrollAnchorRef.current = ''
      prevStreamingRef.current = false
      return
    }
    const isNewMessage = lastMessageKey !== '' && lastMessageKey !== prevScrollAnchorRef.current
    const wasEmpty = prevScrollAnchorRef.current === ''
    const justFinishedStreaming = prevStreamingRef.current && !lastMessageStreaming
    prevScrollAnchorRef.current = lastMessageKey
    prevStreamingRef.current = lastMessageStreaming
    const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight
    const nearBottom = distanceFromBottom < 260

    if (isNewMessage && !wasEmpty && lastMessageKind === 'user') {
      if (typeof el.scrollTo === 'function') {
        el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' })
      } else {
        el.scrollTop = el.scrollHeight
      }
      return
    }
    if ((isNewMessage || lastMessageStreaming || justFinishedStreaming) && nearBottom) {
      el.scrollTop = el.scrollHeight
    }
  }, [
    displayMessages.length,
    lastMessageKey,
    lastMessageKind,
    lastMessageTextLen,
    lastMessageToolCount,
    lastMessageStreaming,
  ])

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
    <div className={cn('relative flex min-h-0 min-w-0 flex-1', isPage && 'gap-3 p-3 pt-1')}>
      {showInlineSidebar ? (
        <aside
          data-agent-sidebar="inline"
          data-state={renderPageInlineSidebar ? (inlineOpen ? 'open' : 'closed') : 'open'}
          aria-hidden={renderPageInlineSidebar ? !inlineOpen : undefined}
          className={cn(
            'flex min-h-0 shrink-0 flex-col overflow-hidden bg-surface',
            renderPageInlineSidebar
              ? cn(
                  'bc-agent-sidebar-enter rounded-2xl border transition-[width,opacity,margin-right,border-color,visibility] duration-[var(--motion-dur-slow)] ease-out-soft motion-reduce:transition-none',
                  inlineOpen
                    ? 'visible mr-0 w-72 border-line-subtle opacity-100'
                    : 'pointer-events-none invisible -mr-3 w-0 border-transparent opacity-0',
                )
              : 'w-48 border-r border-line-subtle',
          )}
        >
          <div className={cn('flex h-full min-h-0 flex-col', renderPageInlineSidebar && 'w-72 shrink-0')}>
            <AgentSessionSidebar {...sidebarProps} />
          </div>
        </aside>
      ) : null}

      <div
        className={cn(
          'flex min-h-0 min-w-0 flex-1 flex-col',
          isPage && 'overflow-hidden rounded-2xl border border-line-subtle bg-surface/50',
        )}
      >
        <div
          key={conversation.activeView === 'history' ? 'chat' : conversation.activeView}
          className={cn(
            'flex min-h-0 flex-1 flex-col',
            !isPage && 'bc-pane-enter',
          )}
        >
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
            onToggleSkill={handleToggleSkill}
            onBack={() => conversation.setActiveView('chat')}
            onOpenSkills={props.onOpenSkills ?? (() => undefined)}
            onNavigate={props.onNavigate}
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
                ref={conversationScrollRef}
                data-agent-conversation
                onScroll={trackScroll}
                className={cn(
                  'thin-scrollbar flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto',
                  isPage && 'bc-agent-stage-enter',
                )}
              >
                {showLoadErrorCard ? (
                  <div
                    role="alert"
                    className="mx-auto flex min-h-full w-full max-w-[960px] flex-col items-center justify-center gap-3 px-6 py-8 text-center"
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
                    className="mx-auto flex min-h-full w-full max-w-[960px] flex-col items-center justify-center gap-2 px-6 py-8 text-center text-body text-danger"
                  >
                    {t('agent.page.unavailable')}
                  </div>
                ) : dataLoading && isPage && displayMessages.length === 0 ? (
                  <div className="mx-auto flex min-h-full w-full max-w-[960px] items-center justify-center px-6 py-8 text-body text-muted">
                    {t('agent.host.loading')}
                  </div>
                ) : displayMessages.length === 0 ? (
                  <div className={cn('flex min-h-full flex-col', isPage && 'mx-auto w-full max-w-[960px]')}>
                    <AgentWelcome
                      descriptionKey={props.config?.welcomeKey ?? 'agent.welcome.empty'}
                      onPick={appendDraft}
                    />
                  </div>
                ) : (
                  <div className={cn(isPage && 'w-full')}>
                    <AgentMessageList
                      messages={displayMessages}
                      skills={skills}
                      onRetryMessage={(message) => {
                        const retry = message.error?.retryText
                        if (retry !== undefined) {
                          conversation.setDraft(retry)
                          return
                        }
                        if (message.id.endsWith(':stream-error')) conversation.retryRun()
                      }}
                      connected={conversation.connected}
                      mediaTasks={props.mediaTasks}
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
              skills={skills}
              autoFocus={props.autoFocusComposer}
              viewTransition={isPage}
              innerClassName={isPage ? 'mx-auto w-full max-w-[960px]' : undefined}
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
                <AgentContextRing
                  usage={context}
                  compacting={conversation.runStatus === 'compacting'}
                  onOpenTrace={() => conversation.setActiveView('trace')}
                />
              }
            />
          </>
        ) : null}
        </div>
      </div>

      {showDrawerSidebar ? (
        <>
          {isPage ? (
            <button
              type="button"
              aria-label={t('agent.session.close')}
              onClick={props.onCloseSidebar ?? (() => conversation.setActiveView('chat'))}
              className="absolute inset-0 z-10 border-0 bg-overlay/40 p-0 animate-in fade-in duration-200"
            />
          ) : null}
          <aside
            data-agent-sidebar="drawer"
            className={cn(
              'absolute bottom-0 left-0 top-0 flex w-[288px] flex-col border-r border-line-subtle bg-surface shadow-xl animate-in fade-in slide-in-from-left-4 duration-200',
              isPage ? 'z-20 rounded-r-2xl' : 'z-10',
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
