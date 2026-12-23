import type { MessageKey } from '@/i18n'
import type { SettingNote } from './types'

/**
 * 切模型归一标注 → 文案 key / 参数（纯函数，UI 与测试共用）。
 * 字段展示名由调用方经 `fieldLabelKeyForKey(note.field)` 取译文，缺译文时回落字段 key。
 */
export interface SettingNoteCopy {
  messageKey: MessageKey
  params: Record<string, string>
}

export function describeSettingNote(note: SettingNote): SettingNoteCopy {
  if (note.reason === 'missing_required') {
    return {
      messageKey: 'canvas.notice.missingRequired',
      params: { from: note.from ?? '' },
    }
  }
  if (note.reason === 'capability_reconcile') {
    if (note.to !== undefined && note.to !== '') {
      return {
        messageKey: 'canvas.notice.reconcile',
        params: { from: note.from ?? '', to: note.to },
      }
    }
    return {
      messageKey: 'canvas.notice.reconcileToDefault',
      params: { from: note.from ?? '' },
    }
  }
  return { messageKey: 'canvas.notice.updated', params: {} }
}