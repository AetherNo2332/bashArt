import { useCallback, useEffect, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useDevice } from '@/shared/device/device-context'
import {
  exportReconciliationFilename,
  previousBusinessDay,
  validateExportDay,
  type ExportDayError,
} from '../model/action'
import type { AdminPorts, AdminWriteResult } from '../model/ports'
import type {
  AdminActionIntent,
  AdminRow,
  AnnouncementWriteInput,
  BannerWriteInput,
  ConfigAction,
  ConfigRowAction,
} from '../model/types'

/**
 * admin 声明驱动动作的唯一 intent → 处理逻辑策略表。
 *
 * - 消费方（`ui/config-list.tsx`）只按声明的 `intent` 触发；不按 `action.key` 分发文案或控件。
 * - `exportPaymentReconciliation`：打开日期对话框（默认昨天 T+1）→ 校验 `YYYY-MM-DD` →
 *   带 `AbortSignal` 调 `ports.exportPaymentReconciliationCsv(day, signal)` → 非空 Blob 经
 *   `foundation/device` 的 `DownloadPort` 触发下载（`reconciliation-<day>.csv`，对象 URL 用后即 revoke）；
 *   `null` / 异常落 Notice 提示，不落假文件。
 * - 公告 / 横幅写链路：表单弹窗提交 → 调对应写端口 → 分类结果（成功 / 不可用 / 失败）落 Notice，
 *   成功后经注入的 `reload` 重读列表；不造本地假成功回执。
 * - 重复确认与组件卸载都会 abort 上一次未完成请求；提示以消息 key 返回，译文在渲染期求值。
 */

export interface ExportReconciliationDialogState {
  intent: AdminActionIntent
  day: string
  dayError: ExportDayError | null
  submitting: boolean
}

/** 公告编辑器弹窗态（创建 / 编辑共用；row 为编辑时的预填行）。 */
export interface AnnouncementDialogState {
  intent: 'createAnnouncement' | 'editAnnouncement'
  row: AdminRow | null
  submitting: boolean
}

/** 横幅编辑器弹窗态（创建 / 编辑共用；row 为编辑时的预填行）。 */
export interface BannerDialogState {
  intent: 'createBanner' | 'editBanner'
  row: AdminRow | null
  submitting: boolean
}

/** 直接行内确认态（关闭公告 / 删除横幅）。 */
export interface ConfirmState {
  intent: 'closeAnnouncement' | 'deleteBanner'
  row: AdminRow
  submitting: boolean
}

export interface AdminActionNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
}

export interface AdminActionController {
  dialog: ExportReconciliationDialogState | null
  announcementDialog: AnnouncementDialogState | null
  bannerDialog: BannerDialogState | null
  confirmState: ConfirmState | null
  notice: AdminActionNotice | null
  triggerAction: (action: ConfigAction | ConfigRowAction, row?: AdminRow | null) => void
  setDialogDay: (day: string) => void
  confirmDialog: () => void
  cancelDialog: () => void
  submitAnnouncement: (input: AnnouncementWriteInput) => Promise<void>
  submitBanner: (input: BannerWriteInput) => Promise<void>
  confirmRowAction: () => Promise<void>
  dismissNotice: () => void
}

export interface AdminActionOptions {
  /** 当前时间（毫秒），默认 `Date.now`；测试注入固定时钟以确定默认业务日。 */
  now?: () => number
  /** 写操作成功后重读列表；由列表视图注入。 */
  reload?: () => void
}

const ANNOUNCEMENT_DONE_KEY: MessageKey = 'admin.announcement.notice.done'
const BANNER_DONE_KEY: MessageKey = 'admin.banner.notice.done'

function doneKeyForIntent(intent: AdminActionIntent): MessageKey {
  switch (intent) {
    case 'createBanner':
    case 'editBanner':
    case 'deleteBanner':
      return BANNER_DONE_KEY
    default:
      return ANNOUNCEMENT_DONE_KEY
  }
}

export function useAdminAction(
  ports: AdminPorts,
  options: AdminActionOptions = {},
): AdminActionController {
  const device = useDevice()
  const now = options.now ?? Date.now
  const reload = options.reload
  const [dialog, setDialog] = useState<ExportReconciliationDialogState | null>(null)
  const [announcementDialog, setAnnouncementDialog] = useState<AnnouncementDialogState | null>(null)
  const [bannerDialog, setBannerDialog] = useState<BannerDialogState | null>(null)
  const [confirmState, setConfirmState] = useState<ConfirmState | null>(null)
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

  const clearTransient = useCallback(() => {
    abortRef.current?.abort()
    abortRef.current = null
    setDialog(null)
    setAnnouncementDialog(null)
    setBannerDialog(null)
    setConfirmState(null)
    setNotice(null)
  }, [])

  const openIntent = useCallback(
    (intent: AdminActionIntent, row: AdminRow | null) => {
      switch (intent) {
        case 'exportPaymentReconciliation': {
          abortRef.current?.abort()
          abortRef.current = null
          setNotice(null)
          setDialog({
            intent,
            day: previousBusinessDay(now()),
            dayError: null,
            submitting: false,
          })
          return
        }
        case 'createAnnouncement':
        case 'editAnnouncement':
          clearTransient()
          setAnnouncementDialog({ intent, row, submitting: false })
          return
        case 'createBanner':
        case 'editBanner':
          clearTransient()
          setBannerDialog({ intent, row, submitting: false })
          return
        case 'closeAnnouncement':
        case 'deleteBanner':
          if (row === null) return
          clearTransient()
          setConfirmState({ intent, row, submitting: false })
          return
        default: {
          const exhaustive: never = intent
          return exhaustive
        }
      }
    },
    [clearTransient, now],
  )

  const triggerAction = useCallback(
    (action: ConfigAction | ConfigRowAction, row?: AdminRow | null) => {
      if (action.intent === undefined) return
      openIntent(action.intent, row ?? null)
    },
    [openIntent],
  )

  const setDialogDay = useCallback((day: string) => {
    setDialog((current) =>
      current === null ? current : { ...current, day, dayError: null },
    )
  }, [])

  const cancelDialog = useCallback(() => {
    abortRef.current?.abort()
    abortRef.current = null
    setDialog(null)
    setAnnouncementDialog(null)
    setBannerDialog(null)
    setConfirmState(null)
  }, [])

  const dismissNotice = useCallback(() => {
    setNotice(null)
  }, [])

  /** 写结果 → Notice；成功后重读列表。 */
  const resolveWriteResult = useCallback(
    (intent: AdminActionIntent, result: AdminWriteResult, closeDialog: () => void) => {
      if (result.ok) {
        closeDialog()
        setNotice({ tone: 'info', messageKey: doneKeyForIntent(intent) })
        reload?.()
        return
      }
      setNotice({
        tone: result.kind === 'unavailable' ? 'warning' : 'danger',
        messageKey:
          result.kind === 'unavailable'
            ? 'admin.action.notice.unavailable'
            : 'admin.action.notice.failed',
      })
    },
    [reload],
  )

  const submitAnnouncement = useCallback(
    async (input: AnnouncementWriteInput) => {
      if (announcementDialog === null) return
      const { intent, row } = announcementDialog
      setAnnouncementDialog({ ...announcementDialog, submitting: true })
      let result: AdminWriteResult
      try {
        result =
          row === null
            ? await ports.createAnnouncement(input)
            : await ports.updateAnnouncement(String(row.id), input)
      } catch {
        setAnnouncementDialog({ ...announcementDialog, submitting: false })
        setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed' })
        return
      }
      resolveWriteResult(intent, result, () => setAnnouncementDialog(null))
    },
    [announcementDialog, ports, resolveWriteResult],
  )

  const submitBanner = useCallback(
    async (input: BannerWriteInput) => {
      if (bannerDialog === null) return
      const { intent, row } = bannerDialog
      setBannerDialog({ ...bannerDialog, submitting: true })
      let result: AdminWriteResult
      try {
        result =
          row === null
            ? await ports.createBanner(input)
            : await ports.updateBanner(String(row.id), input)
      } catch {
        setBannerDialog({ ...bannerDialog, submitting: false })
        setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed' })
        return
      }
      resolveWriteResult(intent, result, () => setBannerDialog(null))
    },
    [bannerDialog, ports, resolveWriteResult],
  )

  const confirmRowAction = useCallback(async () => {
    if (confirmState === null) return
    const { intent, row } = confirmState
    setConfirmState({ ...confirmState, submitting: true })
    let result: AdminWriteResult
    try {
      result =
        intent === 'closeAnnouncement'
          ? await ports.closeAnnouncement(String(row.id))
          : await ports.deleteBanner(String(row.id))
    } catch {
      setConfirmState({ ...confirmState, submitting: false })
      setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed' })
      return
    }
    resolveWriteResult(intent, result, () => setConfirmState(null))
  }, [confirmState, ports, resolveWriteResult])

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

  const confirmDialog = useCallback(() => {
    if (dialog === null) return
    if (dialog.intent === 'exportPaymentReconciliation') {
      void confirmExportReconciliation(dialog.day)
    }
  }, [confirmExportReconciliation, dialog])

  return {
    dialog,
    announcementDialog,
    bannerDialog,
    confirmState,
    notice,
    triggerAction,
    setDialogDay,
    confirmDialog,
    cancelDialog,
    submitAnnouncement,
    submitBanner,
    confirmRowAction,
    dismissNotice,
  }
}
