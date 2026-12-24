import { useCallback, useState } from 'react'
import { canSubmitDraft, normalizePrompt } from '../model/session'

export interface HomeAgentEntry {
  draft: string
  setDraft: (value: string) => void
  canSend: boolean
  sending: boolean
  submit: () => Promise<void>
}

/**
 * 首页 Hero 的 Agent 入口草稿与登录门禁：发送前先 trim 与校验，再等待
 * app 注入的 onRequireAuth；门禁未通过时保留草稿并停在 landing，不建 pending。
 */
export function useHomeAgentEntry(args: {
  onRequireAuth?: () => boolean | Promise<boolean>
  onStart: (prompt: string) => void
}): HomeAgentEntry {
  const [draft, setDraft] = useState('')
  const [sending, setSending] = useState(false)

  const submit = useCallback(async () => {
    if (sending) return
    const prompt = normalizePrompt(draft)
    if (!canSubmitDraft(prompt)) return
    setSending(true)
    try {
      if (args.onRequireAuth && !(await args.onRequireAuth())) return
      args.onStart(prompt)
    } finally {
      setSending(false)
    }
  }, [args, draft, sending])

  return {
    draft,
    setDraft,
    canSend: canSubmitDraft(draft) && !sending,
    sending,
    submit,
  }
}
