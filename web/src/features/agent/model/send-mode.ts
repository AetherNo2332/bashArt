import type { SendMode } from './types'

/**
 * 输入器发送规则纯判定（不碰 DOM / React）。
 *
 * - Shift+Enter → 换行；
 * - Ctrl / ⌘+Enter → 与默认发送方式相反的方式；
 * - Enter → 默认发送方式；
 * - 文本不可提交（空 / 空白）→ 换行，不触发发送。
 */

export type SendAction = 'insert-newline' | SendMode

export interface SendKeyInput {
  shiftKey: boolean
  ctrlKey: boolean
  metaKey: boolean
  defaultMode: SendMode
}

export function resolveSendAction(input: SendKeyInput, canSubmit: boolean): SendAction {
  if (input.shiftKey && !input.ctrlKey && !input.metaKey) return 'insert-newline'
  if (!canSubmit) return 'insert-newline'
  if (input.ctrlKey || input.metaKey) {
    return input.defaultMode === 'queue' ? 'interject' : 'queue'
  }
  return input.defaultMode
}

/** 可提交文本：trim 后非空。 */
export function canSubmitText(text: string): boolean {
  return text.trim().length > 0
}

/** 可提交文本：非空且未超字数上限（缺省上限不限制）。 */
export function canSubmitWithLimit(text: string, charLimit?: number): boolean {
  if (!canSubmitText(text)) return false
  if (charLimit === undefined) return true
  return text.trim().length <= charLimit
}

/** 是否超出字数上限（缺省上限恒为 false）。 */
export function overLimit(text: string, charLimit?: number): boolean {
  if (charLimit === undefined) return false
  return text.trim().length > charLimit
}

/** 是否显示字数：超过上限 80% 才显示（缺省上限恒为 false）。 */
export function showCount(text: string, charLimit?: number): boolean {
  if (charLimit === undefined) return false
  return text.trim().length > charLimit * 0.8
}

/** 发送方式标签：queue / interject 的纯映射（文案 key 在 ui 层取）。 */
export function sendModeLabelKey(mode: SendMode): string {
  return mode === 'queue' ? 'agent.composer.queue' : 'agent.composer.interject'
}
