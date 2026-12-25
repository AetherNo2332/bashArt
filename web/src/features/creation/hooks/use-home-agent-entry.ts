import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  DEFAULT_HOME_AGENT_REASONING_LEVEL,
  homeAgentReasoningOptionsForModel,
  resolveHomeAgentReasoningLevel,
  type HomeAgentModelOption,
  type HomeAgentReasoningOption,
  type HomeAgentStartOptions,
} from '../model/home-agent-model'
import { canSubmitDraft, normalizePrompt } from '../model/session'

const EMPTY_MODELS: readonly HomeAgentModelOption[] = []

export interface HomeAgentEntry {
  draft: string
  setDraft: (value: string) => void
  models: readonly HomeAgentModelOption[]
  modelId: string | undefined
  setModelId: (id: string) => void
  reasoningLevel: string
  setReasoningLevel: (level: string) => void
  reasoningOptions: readonly HomeAgentReasoningOption[]
  canSend: boolean
  sending: boolean
  submit: () => Promise<void>
}

/**
 * 首页 Hero 的 Agent 入口草稿、模型/推理选择与登录门禁：发送前先 trim 与校验，再等待
 * app 注入的 onRequireAuth；门禁未通过时保留草稿并停在 landing，不建 pending。
 */
export function useHomeAgentEntry(args: {
  models?: readonly HomeAgentModelOption[]
  onRequireAuth?: () => boolean | Promise<boolean>
  onStart: (prompt: string, options?: HomeAgentStartOptions) => void
}): HomeAgentEntry {
  const models = args.models ?? EMPTY_MODELS
  const [draft, setDraft] = useState('')
  const [sending, setSending] = useState(false)
  const [selectedModelId, setSelectedModelId] = useState<string | undefined>(() => models[0]?.id)
  const [reasoningLevel, setReasoningLevelState] = useState<string>(
    DEFAULT_HOME_AGENT_REASONING_LEVEL,
  )

  useEffect(() => {
    if (models.length === 0) {
      if (selectedModelId !== undefined) setSelectedModelId(undefined)
      return
    }
    if (selectedModelId === undefined || !models.some((model) => model.id === selectedModelId)) {
      setSelectedModelId(models[0]?.id)
    }
  }, [models, selectedModelId])

  const selectedModel = useMemo(
    () => models.find((model) => model.id === selectedModelId) ?? models[0],
    [models, selectedModelId],
  )

  useEffect(() => {
    if (models.length === 0) {
      if (reasoningLevel !== DEFAULT_HOME_AGENT_REASONING_LEVEL) {
        setReasoningLevelState(DEFAULT_HOME_AGENT_REASONING_LEVEL)
      }
      return
    }
    const next = resolveHomeAgentReasoningLevel(selectedModel?.reasoning, reasoningLevel)
    if (next !== reasoningLevel) setReasoningLevelState(next)
  }, [models.length, selectedModel, reasoningLevel])

  const reasoningOptions = useMemo(
    () => homeAgentReasoningOptionsForModel(selectedModel?.reasoning),
    [selectedModel],
  )

  const setModelId = useCallback(
    (id: string) => {
      setSelectedModelId(id)
      const nextModel = models.find((model) => model.id === id)
      setReasoningLevelState((current) =>
        resolveHomeAgentReasoningLevel(nextModel?.reasoning, current),
      )
    },
    [models],
  )

  const setReasoningLevel = useCallback(
    (level: string) => {
      setReasoningLevelState(resolveHomeAgentReasoningLevel(selectedModel?.reasoning, level))
    },
    [selectedModel],
  )

  const submit = useCallback(async () => {
    if (sending) return
    const prompt = normalizePrompt(draft)
    if (!canSubmitDraft(prompt)) return
    setSending(true)
    try {
      if (args.onRequireAuth && !(await args.onRequireAuth())) return
      const options: HomeAgentStartOptions = {}
      if (selectedModel?.id) options.modelId = selectedModel.id
      if (selectedModel) options.reasoningLevel = reasoningLevel
      args.onStart(prompt, Object.keys(options).length > 0 ? options : undefined)
    } finally {
      setSending(false)
    }
  }, [args, draft, sending, selectedModel, reasoningLevel])

  return {
    draft,
    setDraft,
    models,
    modelId: selectedModel?.id,
    setModelId,
    reasoningLevel,
    setReasoningLevel,
    reasoningOptions,
    canSend: canSubmitDraft(draft) && !sending,
    sending,
    submit,
  }
}
