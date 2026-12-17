import { useCallback, useState } from 'react'
import type { CreationPorts } from '../model/ports'
import type { CreationMessage } from '../model/types'
import { canSubmitDraft, normalizePrompt } from '../model/session'

/**
 * 会话投影：消息流 + 草稿 + 提交闸门。
 *
 * 后端生成 / 任务链路（B-03/B-04）未接入前：submit 只做门禁判断，不追加假消息、
 * 不伪造回执；消息列表保持空态由页面渲染占位。真实提交链路接入后，端口回执在此投影。
 */
export interface CreationSessionApi {
  messages: CreationMessage[]
  draft: string
  busy: boolean
  setDraft: (text: string) => void
  /** 提交门禁：草稿为空返回 false；端口不可用返回 false 并由视图展示缺口文案。 */
  submit: () => Promise<boolean>
  reset: () => void
}

export function useCreationSession(ports: CreationPorts): CreationSessionApi {
  const [messages, setMessages] = useState<CreationMessage[]>([])
  const [draft, setDraft] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = useCallback(async (): Promise<boolean> => {
    const prompt = normalizePrompt(draft)
    if (!canSubmitDraft(prompt)) return false
    if (!ports.available) return false
    setBusy(true)
    try {
      await ports.submitGeneration({
        mode: 'text',
        prompt,
        modelId: null,
        references: [],
        count: 1,
        ratio: null,
      })
      return true
    } finally {
      setBusy(false)
    }
  }, [draft, ports])

  const reset = useCallback(() => {
    setMessages([])
    setDraft('')
    setBusy(false)
  }, [])

  return { messages, draft, busy, setDraft, submit, reset }
}
