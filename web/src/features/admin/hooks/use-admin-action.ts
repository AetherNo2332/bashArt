import { useCallback, useEffect, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useDevice } from '@/shared/device/device-context'
import {
  exportReconciliationFilename,
  previousBusinessDay,
  validateExportDay,
  validateTestRecipient,
  type ExportDayError,
  type TestRecipientError,
} from '../model/action'
import type { AdminPorts, AdminWriteResult } from '../model/ports'
import type { AdminActionIntent, ConfigAction } from '../model/types'

/**
 * admin 声明驱动动作的唯一 intent → 处理逻辑策略表。
 *
 * - 消费方（`ui/config-list.tsx`）只按声明的 `intent` 触发；不按 `action.key` 分发文案或控件。
 * - `exportPaymentReconciliation`：打开日期对话框（默认昨天 T+1）→ 校验 `YYYY-MM-DD` →
 *   带 `AbortSignal` 调 `ports.exportPaymentReconciliationCsv(day, signal)` → 非空 Blob 经
 *   `foundation/device` 的 `DownloadPort` 触发下载（`reconciliation-<day>.csv`，对象 URL 用后即 revoke）；
 *   `null` / 异常落 Notice 提示，不落假文件。
 * - 重复确认与组件卸载都会 abort 上一次未完成请求；提示以消息 key 返回，译文在渲染期求值。
 */

export interface ExportReconciliationDialogState {
  intent: AdminActionIntent
  day: string
  dayError: ExportDayError | null
  recipient: string
  recipientError: TestRecipientError | null
  submitting: boolean
}

export interface AdminActionNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
}

export interface AdminActionController {
  dialog: ExportReconciliationDialogState | null
  notice: AdminActionNotice | null
  triggerAction: (action: ConfigAction) => void
  setDialogDay: (day: string) => void
  setDialogRecipient: (recipient: string) => void
  confirmDialog: () => void
  cancelDialog: () => void
  dismissNotice: () => void
}

export interface AdminActionOptions {
  /** 当前时间（毫秒），默认 `Date.now`；测试注入固定时钟以确定默认业务日。 */
  now?: () => number
}

export function useAdminAction(
  ports: AdminPorts,
  options: AdminActionOptions = {},
): AdminActionController {
  const device = useDevice()
  const now = options.now ?? Date.now
  const [dialog, setDialog] = useState<ExportReconciliationDialogState | null>(null)
  const [notice, setNotice] = useState<AdminActionNotice | null>(null)
  const abortRef = useRef<AbortController | null>(null)

  // 卸载时中止在途导出；结果回调据 signal.aborted 直接退出，不再写状态。
  useEffect(
    () => () => {
      abortRef.current?.abort()
      abortRef.current = null
    },
    [],
  )

  const openIntent = useCallback(
    (intent: AdminActionIntent) => {
      switch (intent) {
        case 'exportPaymentReconciliation': {
          abortRef.current?.abort()
          abortRef.current = null
          setNotice(null)
          setDialog({
            intent,
            day: previousBusinessDay(now()),
            dayError: null,
            recipient: '',
            recipientError: null,
            submitting: false,
          })
          return
        }
        case 'sendTestEmail': {
          abortRef.current?.abort()
          abortRef.current = null
          setNotice(null)
          setDialog({
            intent,
            day: '',
            dayError: null,
            recipient: '',
            recipientError: null,
            submitting: false,
          })
          return
        }
        default: {
          const exhaustive: never = intent
          return exhaustive
        }
      }
    },
    [now],
  )

  const triggerAction = useCallback(
    (action: ConfigAction) => {
      if (action.disabled === true || action.intent === undefined) return
      openIntent(action.intent)
    },
    [openIntent],
  )

  const setDialogDay = useCallback((day: string) => {
    setDialog((current) =>
      current === null ? current : { ...current, day, dayError: null },
    )
  }, [])

  const setDialogRecipient = useCallback((recipient: string) => {
    setDialog((current) =>
      current === null ? current : { ...current, recipient, recipientError: null },
    )
  }, [])

  const cancelDialog = useCallback(() => {
    abortRef.current?.abort()
    abortRef.current = null
    setDialog(null)
  }, [])

  const dismissNotice = useCallback(() => {
    setNotice(null)
  }, [])

  const confirmExportReconciliation = useCallback(
    async (dayInput: string) => {
      // 重复确认：先中止上一次在途请求，再按本次输入继续。
      abortRef.current?.abort()
      abortRef.current = null

      const day = dayInput.trim()
      const dayError = validateExportDay(day)
      if (dayError !== null) {
        setDialog((current) =>
          current === null ? current : { ...current, day: dayInput, dayError, submitting: false },
        )
        return
      }

      setNotice(null)
      setDialog((current) =>
        current === null ? current : { ...current, day, dayError: null, submitting: true },
      )

      const controller = new AbortController()
      abortRef.current = controller

      let blob: Blob | null
      try {
        blob = await ports.exportPaymentReconciliationCsv(day, controller.signal)
      } catch {
        if (controller.signal.aborted) return
        if (abortRef.current === controller) abortRef.current = null
        setDialog(null)
        setNotice({ tone: 'danger', messageKey: 'admin.exportReconciliation.notice.failed' })
        return
      }
      if (controller.signal.aborted) return
      if (abortRef.current === controller) abortRef.current = null

      if (blob === null) {
        setDialog(null)
        setNotice({
          tone: 'warning',
          messageKey: 'admin.exportReconciliation.notice.unavailable',
        })
        return
      }

      // 对象 URL 生命周期留在 hook（与 use-debug-export 同一约定）：触发下载后立即 revoke。
      const url = device.download.createObjectUrl(blob)
      try {
        device.download.triggerDownload(url, exportReconciliationFilename(day))
      } finally {
        device.download.revokeObjectUrl(url)
      }
      setDialog(null)
      setNotice({ tone: 'info', messageKey: 'admin.exportReconciliation.notice.done' })
    },
    [device, ports],
  )

  const confirmTestEmail = useCallback(
    async (recipientInput: string) => {
      abortRef.current?.abort()
      abortRef.current = null

      const recipient = recipientInput.trim()
      const recipientError = validateTestRecipient(recipient)
      if (recipientError !== null) {
        setDialog((current) =>
          current === null ? current : { ...current, recipient: recipientInput, recipientError, submitting: false },
        )
        return
      }

      setNotice(null)
      setDialog((current) =>
        current === null ? current : { ...current, recipient, recipientError: null, submitting: true },
      )

      const controller = new AbortController()
      abortRef.current = controller

      let result: AdminWriteResult
      try {
        result = await ports.sendTestEmail(recipient, controller.signal)
      } catch {
        if (controller.signal.aborted) return
        if (abortRef.current === controller) abortRef.current = null
        setDialog(null)
        setNotice({ tone: 'danger', messageKey: 'admin.mail.notice.testFailed' })
        return
      }
      if (controller.signal.aborted) return
      if (abortRef.current === controller) abortRef.current = null

      if (!result.ok) {
        setDialog(null)
        setNotice({ tone: 'danger', messageKey: 'admin.mail.notice.testFailed' })
        return
      }
      setDialog(null)
      setNotice({ tone: 'info', messageKey: 'admin.mail.notice.testDone' })
    },
    [ports],
  )

  const confirmDialog = useCallback(() => {
    if (dialog === null) return
    switch (dialog.intent) {
      case 'exportPaymentReconciliation':
        void confirmExportReconciliation(dialog.day)
        return
      case 'sendTestEmail':
        void confirmTestEmail(dialog.recipient)
        return
      default: {
        const exhaustive: never = dialog.intent
        return exhaustive
      }
    }
  }, [confirmExportReconciliation, confirmTestEmail, dialog])

  return {
    dialog,
    notice,
    triggerAction,
    setDialogDay,
    setDialogRecipient,
    confirmDialog,
    cancelDialog,
    dismissNotice,
  }
}