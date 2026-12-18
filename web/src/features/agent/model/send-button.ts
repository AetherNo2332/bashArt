import type { SendMode } from './types'

/**
 * 发送按钮状态机纯投影：连接态 / 可提交 / 发送方式 / 提交模式 / 发送中
 * → 文案 key、图标语义与 busy 标记。文案与图标渲染在 ui 层，本文件不碰 React / i18n。
 */

/** 提交模式：普通发送 / 排队 / 插话 / 编辑排队条目保存。 */
export type SubmitMode = 'send' | 'queue' | 'interject' | 'save'

export type SendButtonIcon = 'send' | 'sending' | 'queue' | 'interject' | 'save'

export interface SendButtonView {
  labelKey: string
  icon: SendButtonIcon
  busy: boolean
}

export interface SendButtonInput {
  connected: boolean
  canSubmit: boolean
  sendMode: SendMode
  submitMode?: SubmitMode
  sending?: boolean
}

/** 主按钮是否可点：已接入且文本可提交（超限 / 空文本由调用方另行禁用）。 */
export function sendButtonEnabled(input: SendButtonInput): boolean {
  return input.connected && input.canSubmit
}

export function resolveSendButton(input: SendButtonInput): SendButtonView {
  if (input.submitMode === 'save') {
    return { labelKey: 'agent.composer.save', icon: 'save', busy: false }
  }
  if (input.sending) {
    return { labelKey: 'agent.composer.sending', icon: 'sending', busy: true }
  }
  if (input.submitMode === 'send') {
    return { labelKey: 'agent.composer.send', icon: 'send', busy: false }
  }
  if (input.sendMode === 'interject') {
    return { labelKey: 'agent.composer.interject', icon: 'interject', busy: false }
  }
  return { labelKey: 'agent.composer.queue', icon: 'queue', busy: false }
}
