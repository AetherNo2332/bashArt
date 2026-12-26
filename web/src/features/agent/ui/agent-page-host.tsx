import { useEffect, useMemo, useRef, useState } from 'react'
import { useStore } from 'zustand'
import type { AgentPorts } from '../api/ports'
import { useAgentConversation } from '../hooks/use-agent-conversation'
import { useAgentData } from '../hooks/use-agent-data'
import { useAgentPanelConfig } from '../hooks/use-agent-panel-config'
import { registerBuiltinAgentPanelConfigs, platformPanelDeclaration } from '../model/configs'
import { describeConfigStatus } from '../model/panel-config'
import { registerBuiltinAgentPanelAdapters } from '../model/run-request'
import { getAgentPanelAdapter } from '../model/run-request/registry'
import { createAgentStore } from '../model/store'
import type { AgentMessage, AgentPanelBindings } from '../model/types'
import { AgentPage } from './agent-page'
import { AgentSkillLibraryModal } from './agent-skill-library-modal'

// 幂等注册内置配置与适配器，确保首帧（含 StrictMode 首发前）即可取得 platform 配置与适配器。
registerBuiltinAgentPanelConfigs()
registerBuiltinAgentPanelAdapters()

export interface AgentPageStart {
  prompt: string
  idempotencyKey: string
  modelId?: string
  reasoningLevel?: string
}

export interface AgentPageHostProps {
  ports: AgentPorts
  sessionId?: string
  start?: AgentPageStart | null
  onSessionCreated?: (sessionId: string) => void
  onSelectSession?: (sessionId: string) => void
  onNewSession?: () => void
  onExitHome?: () => void
  /** app 注入的导航回调（技能库“去 /skills 管理”等）；feature 不直连 router。 */
  onNavigate?: (to: string) => void
}

/**
 * 整页宿主（/agent、/agent/new、/agent/:sessionId）：
 * - 每次挂载新建独立 createAgentStore()，与全局悬浮面板 useAgentStore 完全隔离；
 * - 固定 platform/self，启用 skills（经 `/api/skills/resolved?scope=platform` 拉取并随发送体携带 `skill_ids`）；
 * - 新建首发拿到 sessionId 回执后触发 onSessionCreated(sid)；随后同一实例接收相同 sessionId prop 时
 *   直接跳过 loadSession，保护活跃 SSE 流式输出不被中断。
 */
export function AgentPageHost(props: AgentPageHostProps) {
  const [store] = useState(() => {
    const created = createAgentStore()
    const initialModelId = props.start?.modelId?.trim()
    const initialReasoningLevel = props.start?.reasoningLevel?.trim()
    if (initialModelId) created.getState().setModelId(initialModelId)
    if (initialReasoningLevel) created.getState().setReasoningLevel(initialReasoningLevel)
    return created
  })
  const [skillsOpen, setSkillsOpen] = useState(false)
  const bindings = useMemo<AgentPanelBindings>(() => ({ extensions: [] }), [])
  const targetSessionId = props.sessionId?.trim() ?? ''

  useEffect(() => {
    registerBuiltinAgentPanelConfigs()
    registerBuiltinAgentPanelAdapters()
  }, [])

  useAgentData({
    ports: props.ports,
    declaration: platformPanelDeclaration,
    store,
    mode: 'blank',
    loadSkills: true,
  })

  const config = useAgentPanelConfig(platformPanelDeclaration, store)
  const adapter = getAgentPanelAdapter('platform')
  const status = describeConfigStatus(platformPanelDeclaration.configId)

  const onNewSessionRef = useRef(props.onNewSession)
  onNewSessionRef.current = props.onNewSession
  const onExitHomeRef = useRef(props.onExitHome)
  onExitHomeRef.current = props.onExitHome
  const onSessionCreatedRef = useRef(props.onSessionCreated)
  onSessionCreatedRef.current = props.onSessionCreated

  const conversation = useAgentConversation({
    ports: props.ports,
    adapter,
    declaration: platformPanelDeclaration,
    scopeId: 'self',
    store,
    onActiveSessionRemoved: () => onNewSessionRef.current?.(),
  })

  const sessionId = useStore(store, (state) => state.sessionId)
  const startedKeyRef = useRef<string | null>(null)
  const createdSessionIdRef = useRef('')
  const prevTargetSessionIdRef = useRef(targetSessionId)
  const scopeRef = useRef(props.ports.accountScope)

  // 账号切换：作废旧会话状态并回调返回首页。
  useEffect(() => {
    if (scopeRef.current === props.ports.accountScope) return
    scopeRef.current = props.ports.accountScope
    startedKeyRef.current = null
    createdSessionIdRef.current = ''
    conversation.resetConversation({ clearPreferences: true })
    onExitHomeRef.current?.()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [props.ports.accountScope])

  // URL sessionId 同步：仅当 targetSessionId 与 store 当前 sessionId 不一致时才拉快照。
  useEffect(() => {
    const prevTarget = prevTargetSessionIdRef.current
    prevTargetSessionIdRef.current = targetSessionId
    const currentStoreSessionId = store.getState().sessionId
    if (targetSessionId === '') {
      if (prevTarget !== '') {
        startedKeyRef.current = null
        createdSessionIdRef.current = ''
        if (currentStoreSessionId !== '') {
          conversation.resetConversation()
        } else {
          store.getState().setDataError(null)
          store.getState().setDataLoading(false)
        }
      }
      return
    }
    // 关键不变量：刚由本实例 startPrompt 落地的会话 id 回填 URL 时不断 SSE、不重拉快照。
    if (targetSessionId === currentStoreSessionId) return
    conversation.switchSession(targetSessionId)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [targetSessionId, props.ports.transport])

  // 消费 /agent/new 一次性首发 state；微任务延迟避开 StrictMode 首次假卸载 abort。
  useEffect(() => {
    const start = props.start
    if (!start || targetSessionId !== '') return
    const key = start.idempotencyKey
    if (startedKeyRef.current === key) return
    let cancelled = false
    Promise.resolve().then(() => {
      if (cancelled || startedKeyRef.current === key) return
      startedKeyRef.current = key
      const modelId = start.modelId?.trim()
      const reasoningLevel = start.reasoningLevel?.trim()
      if (modelId) store.getState().setModelId(modelId)
      if (reasoningLevel) store.getState().setReasoningLevel(reasoningLevel)
      conversation.startPrompt(start.prompt, { idempotencyKey: key })
    })
    return () => {
      cancelled = true
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    props.start?.idempotencyKey,
    props.start?.prompt,
    props.start?.modelId,
    props.start?.reasoningLevel,
    targetSessionId,
  ])

  // 首发回执拿到 sessionId 后通知路由层 replace 到 /agent/:sessionId（无 state）。
  useEffect(() => {
    if (targetSessionId !== '') return
    if (sessionId === '') {
      createdSessionIdRef.current = ''
      return
    }
    if (createdSessionIdRef.current === sessionId) return
    createdSessionIdRef.current = sessionId
    onSessionCreatedRef.current?.(sessionId)
  }, [sessionId, targetSessionId])

  const pendingStartMessage = useMemo<AgentMessage | null>(() => {
    if (!props.start || targetSessionId !== '') return null
    const pendingKey = `page:pending:${props.start.idempotencyKey}`
    return {
      id: pendingKey,
      clientKey: pendingKey,
      kind: 'user',
      author: 'user',
      text: props.start.prompt,
      reasoning: [],
      toolCalls: [],
      attachments: [],
      createdAt: 0,
    }
  }, [props.start, targetSessionId])

  const handleSelectSession = (nextSessionId: string) => {
    if (props.onSelectSession) {
      props.onSelectSession(nextSessionId)
      return
    }
    if (nextSessionId !== store.getState().sessionId) {
      conversation.switchSession(nextSessionId)
    }
  }

  const handleNewSession = () => {
    startedKeyRef.current = null
    createdSessionIdRef.current = ''
    conversation.resetConversation()
    props.onNewSession?.()
  }

  // 默认 / 锁定技能始终自动生效：即使历史快照把它带回 skillIds，也不允许经 toggle 移除。
  const handleToggleSkill = (id: string) => {
    if (store.getState().skills.some((skill) => skill.id === id && (skill.locked || skill.source === 'default'))) return
    conversation.toggleSkill(id)
  }

  return (
    <>
      <AgentPage
        store={store}
        conversation={conversation}
        config={config}
        bindings={bindings}
        status={status}
        pendingStartMessage={pendingStartMessage}
        autoFocusComposer={Boolean(props.start && targetSessionId === '')}
        onSelectSession={handleSelectSession}
        onNewSession={handleNewSession}
        skillsOpen={skillsOpen}
        onOpenSkills={() => setSkillsOpen(true)}
        onNavigate={props.onNavigate}
      />
      <AgentSkillLibraryModal
        open={skillsOpen}
        onClose={() => setSkillsOpen(false)}
        store={store}
        onToggleSkill={handleToggleSkill}
        onNavigate={props.onNavigate}
      />
    </>
  )
}
