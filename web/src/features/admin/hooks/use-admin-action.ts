import { useCallback, useEffect, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import type { ProtocolCapabilitySpecDTO, ProtocolMetadataDTO } from '@/capabilities/protocol'
import { useDevice } from '@/shared/device/device-context'
import {
  exportReconciliationFilename,
  failureOf,
  formatFailure,
  previousBusinessDay,
  rowRevision,
  validateExportDay,
  validateTestRecipient,
  type ExportDayError,
  type TestRecipientError,
} from '../model/action'
import type {
  AdminActionResult,
  AdminDeleteSummary,
  AdminPorts,
  AdminWriteResult,
  ProbeRow,
  UpstreamCandidateRow,
} from '../model/ports'
import type {
  AdminActionIntent,
  AdminRow,
  AdminUserGroupDraft,
  AnnouncementWriteInput,
  BannerWriteInput,
ChannelModelWriteInput,
  ChannelWriteInput,
  BillingBulkResolveResult,
  BillingResolveDraft,
  ConfigAction,
  ConfigRowAction,
  AdminPaymentOrderResult,
  AdminPaymentReconcileResult,
  LogicalModelDraft,
  LogicalModelDetailView,
  LogicalPriceSKUDraft,
  LogicalRevisionDraft,
  LogicalRouteDraft,
  RedeemBatchCreateResult,
  RedeemBatchDraft,
} from '../model/types'

/**
 * admin 声明驱动动作的唯一 intent → 处理逻辑策略表。
 *
 * - 消费方（`ui/config-list.tsx`）只按声明的 `intent` 触发；不按 `action.key` 分发文案或控件。
 * - `exportPaymentReconciliation`：打开日期对话框（默认昨天 T+1）→ 校验 `YYYY-MM-DD` →
 *   带 `AbortSignal` 调 `ports.exportPaymentReconciliationCsv(day, signal)` → 非空 Blob 经
 *   `foundation/device` 的 DownloadPort 触发下载；失败抛出分类化错误时保留 kind / message
 *   落 Notice 明细，无真实 Blob 不落假文件、不伪造成功。
 * - `runPaymentReconciliation`：打开手动对账日期对话框 → 校验 → 调
 *   `ports.runPaymentReconciliation(day)` → 成功用真实 ReconcileReport 摘要落 Notice 并刷新列表；
 *   失败保留分类原因，不伪造对账结果。
 * - `queryPaymentOrder` / `closePaymentOrder`：行内订单动作先二次确认（关单 danger），
 *   确认后调真实查单 / 关单端口；成功展示后端返回的真实订单状态并刷新列表，失败保持
 *   对话框错误与 Notice 明细，不伪造成功。
 * - 渠道 / 模型写轴：启停、排序、上游拉取 / 导入、探测；结果经分类化写回执落 Notice，
 *   成功后回调 `onReload` 重读列表；失败保留后端 reason，不造假成功。
 * - 公告 / 横幅写链路：表单弹窗提交 → 调对应写端口 → 分类结果（成功 / 不可用 / 失败）落 Notice，
 *   成功后经注入的 `onReload` 重读列表；不造本地假成功回执。
 * - 重复确认与组件卸载都会 abort 上一次未完成请求；提示以消息 key 返回，译文在渲染期求值。
 */

export interface ExportReconciliationDialogState {
  intent:
    | 'exportPaymentReconciliation'
    | 'sendTestEmail'
    | 'exportPaymentOrders'
    | 'exportPaymentRuns'
    | 'exportPaymentItems'
  day: string
  dayError: ExportDayError | null
  recipient: string
  recipientError: TestRecipientError | null
  submitting: boolean
}

/** 手动对账日期对话框态（与 legacy 导出对话框分开：执行对账会写入对账批次）。 */
export interface ReconcileDialogState {
  day: string
  dayError: ExportDayError | null
  submitting: boolean
  error: string | null
}

/** 查单 / 关单二次确认对话框态；错误保留在对话框内直到重试或取消。 */
export interface PaymentOrderDialogState {
  intent: 'queryPaymentOrder' | 'closePaymentOrder'
  row: AdminRow
  submitting: boolean
  error: string | null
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

/** 用户分组编辑器弹窗态（创建 / 编辑共用；row 为编辑时的预填行）。 */
export interface GroupDialogState {
  intent: 'createUserGroup' | 'editUserGroup'
  row: AdminRow | null
  submitting: boolean
}

/** 渠道编辑器弹窗态（创建 / 编辑共用；row 为编辑时的预填行）。 */
export interface ChannelDialogState {
  intent: 'createChannel' | 'editChannel'
  row: AdminRow | null
  submitting: boolean
}

/** 渠道模型编辑器弹窗态（创建 / 编辑共用；row 为编辑时的预填行）。 */
export interface ChannelModelDialogState {
  intent: 'createChannelModel' | 'editChannelModel'
  row: AdminRow | null
  submitting: boolean
}

/** 逻辑模型编辑器弹窗态（创建 / 编辑共用；row 为编辑时的预填行）。 */
export interface LogicalModelDialogState {
  intent: 'createLogicalModel' | 'editLogicalModel'
  row: AdminRow | null
  submitting: boolean
}

/** 发布逻辑模型修订弹窗态（capability spec + defaults JSON）。 */
export interface PublishDialogState {
  modelId: string
  code: string
  /** 发布目标渠道模型的协议 id（由 source_channel_model_id 解析）；无来源时省略，能力编辑器走 Textarea 降级。 */
  protocolId?: string
  submitting: boolean
}

/**
 * 纯查表：按协议 id 从目录取能力规格。
 * 不按 id 硬编码分支，找不到 / 无声明一律 undefined（由弹窗降级为 Textarea）。
 */
export function capabilityOf(
  protocols: readonly ProtocolMetadataDTO[],
  protocolId: string | undefined,
): ProtocolCapabilitySpecDTO | undefined {
  if (protocolId === undefined || protocolId === '') return undefined
  return protocols.find((protocol) => protocol.id === protocolId)?.capabilities
}

/**
 * 逻辑模型路由 / 价格 SKU 详情弹窗态。
 * `revisionId` 来自 detail.revision.id（冻结修订），未发布修订时为 null 并禁止写入。
 */
export interface LogicDetailDialogState {
  mode: 'routes' | 'skus'
  modelId: string
  code: string
  revisionId: string | null
  detail: LogicalModelDetailView | null
  loading: boolean
  submitting: boolean
}

/** 直接行内确认态（关闭公告 / 删除横幅 / 删除用户分组 / 删除渠道或模型 / 归档逻辑模型）。 */
export interface ConfirmState {
  intent:
    | 'closeAnnouncement'
    | 'deleteBanner'
    | 'deleteUserGroup'
    | 'deleteChannel'
    | 'deleteChannelModel'
    | 'archiveLogicalModel'
  row: AdminRow
  submitting: boolean
}

/** 新建兑换码批次弹窗态：提交中 / 一次性明文码回执（成功后仅本次展示）。 */
export interface CreateBatchDialogState {
  submitting: boolean
  result: RedeemBatchCreateResult | null
}

/** 单订单核对弹窗态（行内结算 / 退款；row 为订单行，action 由行动作 key 派生）。 */
export interface ResolveDialogState {
  row: AdminRow
  action: 'settle' | 'refund'
  submitting: boolean
  error: string | null
}

/** 批量核对弹窗态：动作 / 输入订单 / 汇总结果（逐条失败原因如实展示）。 */
export interface BulkDialogState {
  action: 'settle' | 'refund'
  submitting: boolean
  result: BillingBulkResolveResult | null
  error: string | null
}

/** 手工调额弹窗态。 */
export interface GrantDialogState {
  submitting: boolean
  error: string | null
}

/** 上游导入对话框状态：候选与勾选键集合。 */
export interface ImportDialogState {
  channelId: string
  candidates: UpstreamCandidateRow[]
  selected: string[]
  submitting: boolean
  error: string | null
}

export interface AdminActionNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  /** 渲染期插值参数（如真实对账计数 / 订单状态）；由 `t(messageKey, params)` 求值。 */
  params?: Record<string, string | number>
  /** 分类化后端原因（可选），渲染期附在文案后。 */
  detail?: string
  /** 多条逐项失败原因（如渠道导入部分失败），渲染期逐条列出。 */
  details?: readonly string[]
}

export interface AdminActionController {
  dialog: ExportReconciliationDialogState | null
  importDialog: ImportDialogState | null
  announcementDialog: AnnouncementDialogState | null
  bannerDialog: BannerDialogState | null
groupDialog: GroupDialogState | null
  channelDialog: ChannelDialogState | null
  channelModelDialog: ChannelModelDialogState | null
  logicalModelDialog: LogicalModelDialogState | null
  publishDialog: PublishDialogState | null
  /** 按需加载并缓存的协议目录；未加载 / 读取失败为空数组。 */
  protocols: readonly ProtocolMetadataDTO[]
  /** 当前发布目标协议的能力规格；无协议 id / 无声明时为 undefined。 */
  publishCapabilitySpec: ProtocolCapabilitySpecDTO | undefined
  logicDetailDialog: LogicDetailDialogState | null
  confirmState: ConfirmState | null
  createBatchDialog: CreateBatchDialogState | null
  reconcileDialog: ReconcileDialogState | null
  orderDialog: PaymentOrderDialogState | null
  resolveDialog: ResolveDialogState | null
  bulkDialog: BulkDialogState | null
  grantDialog: GrantDialogState | null
  notice: AdminActionNotice | null
  triggerAction: (action: ConfigAction | ConfigRowAction, row?: AdminRow | null) => void
  triggerRowAction: (action: ConfigAction, row: AdminRow, rows: AdminRow[], target: 'channel' | 'model') => void
  setDialogDay: (day: string) => void
  setDialogRecipient: (recipient: string) => void
  setReconcileDay: (day: string) => void
  confirmDialog: () => void
  confirmReconcile: () => void
  confirmOrderAction: () => void
  cancelDialog: () => void
  toggleCandidate: (modelKey: string) => void
  confirmImport: () => void
  cancelImport: () => void
  submitAnnouncement: (input: AnnouncementWriteInput) => Promise<void>
  submitBanner: (input: BannerWriteInput) => Promise<void>
submitGroup: (input: AdminUserGroupDraft) => Promise<void>
  submitChannel: (input: ChannelWriteInput) => Promise<void>
  submitChannelModel: (input: ChannelModelWriteInput) => Promise<void>
  /** 新建 / 编辑逻辑模型：按 dialog.intent 调 create / update，成功关弹窗并刷新列表。 */
  submitLogicalModel: (input: LogicalModelDraft) => Promise<void>
  /** 发布逻辑模型修订：把 capability spec + defaults JSON 写到冻结修订。 */
  submitLogicalRevision: (input: LogicalRevisionDraft) => Promise<void>
  /** 打开路由 / SKU 管理详情：拉取 detail，revisionId 取 revision.id（未发布为 null）。 */
  openLogicDetail: (mode: 'routes' | 'skus', row: AdminRow) => Promise<void>
  saveLogicRoute: (input: LogicalRouteDraft) => Promise<void>
  deleteLogicRoute: (id: string) => Promise<void>
  saveLogicSku: (input: LogicalPriceSKUDraft) => Promise<void>
  deleteLogicSku: (id: string) => Promise<void>
  /** 清空逻辑模型相关三个弹窗。 */
  cancelLogicDialog: () => void
  confirmRowAction: () => Promise<void>
  dismissNotice: () => void
  /** 导出指定批次的对账明细 CSV（抽屉上下文携带 runId）。 */
  exportItems: (runId: string) => void
  /** 把用户选中的渠道配置文件交给端口导入；结果经分类化 Notice 回执，成功后重读列表。 */
  importChannelsConfigFile: (file: File) => Promise<void>
  /** 禁用兑换码批次；返回是否成功（成功后由调用方重读父列表）。 */
  disableBatch: (id: string, note?: string) => Promise<boolean>
  /** 禁用单条兑换码；返回是否成功。 */
  disableCode: (id: string, note?: string) => Promise<boolean>
/**
   * 批量删除后台存储资源；透传后端 deleted / failed / referenced 仲裁摘要。
   * 分类化错误向上抛出，由调用方如实展示，不在此伪造成功回执。
   */
  deleteResources: (ids: string[]) => Promise<AdminDeleteSummary>
  /** 提交新建兑换码批次；成功后回执携带一次性明文码清单。 */
  submitCreateBatch: (draft: RedeemBatchDraft) => Promise<void>
  /** 关闭一次性明文码回执（关闭后不可回显）；触发重读批次列表。 */
  dismissCreateBatchResult: () => void
  /** 提交单订单核对（结算 / 退款）。 */
  submitResolve: (draft: BillingResolveDraft) => Promise<void>
  /** 提交批量核对；入参为逐条订单草稿。 */
  submitBulk: (items: BillingResolveDraft[]) => Promise<void>
  /** 提交手工调额。 */
  submitGrant: (draft: { userId: string; amountMicrocredits: number; memo?: string }) => Promise<void>
}

export interface AdminActionOptions {
  /** 当前时间（毫秒），默认 `Date.now`；测试注入固定时钟以确定默认业务日。 */
  now?: () => number
  /** 写操作成功后重读列表的回调。 */
  onReload?: () => void
}

const ANNOUNCEMENT_DONE_KEY: MessageKey = 'admin.announcement.notice.done'
const BANNER_DONE_KEY: MessageKey = 'admin.banner.notice.done'

function doneKeyForIntent(intent: AdminActionIntent): MessageKey {
  switch (intent) {
    case 'createBanner':
    case 'editBanner':
    case 'deleteBanner':
      return BANNER_DONE_KEY
    case 'createChannel':
    case 'editChannel':
    case 'deleteChannel':
      return 'admin.channel.notice.done'
    case 'createChannelModel':
    case 'editChannelModel':
    case 'deleteChannelModel':
      return 'admin.channelModel.notice.done'
    case 'createLogicalModel':
      return 'admin.logicalModel.notice.created'
    case 'editLogicalModel':
      return 'admin.logicalModel.notice.updated'
    case 'publishLogicalRevision':
      return 'admin.logicalModel.notice.published'
    default:
      return ANNOUNCEMENT_DONE_KEY
  }
}

/** 导出失败 → Notice：unavailable 保留原有警告口径，其余（forbidden / 校验 / 网络）落真实失败明细。 */
function exportFailureNotice(error: unknown): AdminActionNotice {
  const failure = failureOf(error)
  if (failure.kind === 'unavailable') {
    return failure.message.trim().length > 0
      ? {
          tone: 'warning',
          messageKey: 'admin.exportReconciliation.notice.unavailable',
          detail: formatFailure(failure),
        }
      : { tone: 'warning', messageKey: 'admin.exportReconciliation.notice.unavailable' }
  }
  return {
    tone: 'danger',
    messageKey: 'admin.exportReconciliation.notice.failed',
    detail: formatFailure(failure),
  }
}

/** 写轴分类化失败 → Notice：始终带 `kind: message` 明细，不伪装成功。 */
function writeFailureNotice(
  messageKey: MessageKey,
  failure: { kind: string; message?: string },
): AdminActionNotice {
  return { tone: 'danger', messageKey, detail: formatFailure(failure) }
}

export function useAdminAction(
  ports: AdminPorts,
  options: AdminActionOptions = {},
): AdminActionController {
  const device = useDevice()
  const now = options.now ?? Date.now
  const onReload = options.onReload
  const [dialog, setDialog] = useState<ExportReconciliationDialogState | null>(null)
  const [importDialog, setImportDialog] = useState<ImportDialogState | null>(null)
  const [announcementDialog, setAnnouncementDialog] = useState<AnnouncementDialogState | null>(null)
  const [bannerDialog, setBannerDialog] = useState<BannerDialogState | null>(null)
const [groupDialog, setGroupDialog] = useState<GroupDialogState | null>(null)
  const [channelDialog, setChannelDialog] = useState<ChannelDialogState | null>(null)
  const [channelModelDialog, setChannelModelDialog] = useState<ChannelModelDialogState | null>(null)
  const [logicalModelDialog, setLogicalModelDialog] = useState<LogicalModelDialogState | null>(null)
  const [publishDialog, setPublishDialog] = useState<PublishDialogState | null>(null)
  const [logicDetailDialog, setLogicDetailDialog] = useState<LogicDetailDialogState | null>(null)
  const [confirmState, setConfirmState] = useState<ConfirmState | null>(null)
  const [createBatchDialog, setCreateBatchDialog] = useState<CreateBatchDialogState | null>(null)
  const [reconcileDialog, setReconcileDialog] = useState<ReconcileDialogState | null>(null)
  const [orderDialog, setOrderDialog] = useState<PaymentOrderDialogState | null>(null)
  const [resolveDialog, setResolveDialog] = useState<ResolveDialogState | null>(null)
  const [bulkDialog, setBulkDialog] = useState<BulkDialogState | null>(null)
  const [grantDialog, setGrantDialog] = useState<GrantDialogState | null>(null)
  const [notice, setNotice] = useState<AdminActionNotice | null>(null)
  const abortRef = useRef<AbortController | null>(null)

  // 协议目录：首次打开渠道模型 / 发布修订弹窗时读一次并缓存；不轮询，失败静默降级为空目录。
  const [protocols, setProtocols] = useState<readonly ProtocolMetadataDTO[]>([])
  const protocolsLoadRef = useRef<Promise<readonly ProtocolMetadataDTO[]> | null>(null)
  const protocolsAliveRef = useRef(true)

  useEffect(() => {
    protocolsAliveRef.current = true
    return () => {
      protocolsAliveRef.current = false
    }
  }, [])

  const loadProtocols = useCallback(() => {
    if (protocolsLoadRef.current !== null) return protocolsLoadRef.current
    const pending = ports
      .listProtocols()
      .then((rows) => {
        if (protocolsAliveRef.current) setProtocols(rows)
        return rows
      })
      .catch(() => {
        if (protocolsAliveRef.current) setProtocols([])
        return [] as readonly ProtocolMetadataDTO[]
      })
    protocolsLoadRef.current = pending
    return pending
  }, [ports])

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
    setImportDialog(null)
    setAnnouncementDialog(null)
    setBannerDialog(null)
setGroupDialog(null)
    setChannelDialog(null)
    setChannelModelDialog(null)
    setLogicalModelDialog(null)
    setPublishDialog(null)
    setLogicDetailDialog(null)
    setConfirmState(null)
    setCreateBatchDialog(null)
    setReconcileDialog(null)
    setOrderDialog(null)
    setResolveDialog(null)
    setBulkDialog(null)
    setGrantDialog(null)
    setNotice(null)
  }, [])

  // 直接导出（无日期对话框）：订单 / 批次列表按当前筛选拉 CSV，真实 Blob 经设备下载；
  // 分类化失败保留真实原因落 Notice，无 Blob 不触发下载；在途请求随卸载或重复触发 abort。
  const runDirectExport = useCallback(
    async (loader: (signal: AbortSignal) => Promise<Blob>, filename: string) => {
      abortRef.current?.abort()
      abortRef.current = null
      setNotice(null)
      const controller = new AbortController()
      abortRef.current = controller
      let blob: Blob
      try {
        blob = await loader(controller.signal)
      } catch (err) {
        if (controller.signal.aborted) return
        if (abortRef.current === controller) abortRef.current = null
        setNotice(exportFailureNotice(err))
        return
      }
      if (controller.signal.aborted) return
      if (abortRef.current === controller) abortRef.current = null
      if (!(blob instanceof Blob)) {
        setNotice({ tone: 'warning', messageKey: 'admin.exportReconciliation.notice.unavailable' })
        return
      }
      const url = device.download.createObjectUrl(blob)
      try {
        device.download.triggerDownload(url, filename)
      } finally {
        device.download.revokeObjectUrl(url)
      }
      setNotice({ tone: 'info', messageKey: 'admin.exportReconciliation.notice.done' })
    },
    [device],
  )

  // 渠道配置导出：端口返回 JSON Blob（无 signal）；真实 Blob 经设备端口下载，
  // null / 非 Blob / 异常一律落不可用提示，不伪造下载文件。
  const runConfigExport = useCallback(async () => {
    setNotice(null)
    let blob: Blob | null
    try {
      blob = await ports.exportChannelsConfig()
    } catch {
      setNotice({ tone: 'warning', messageKey: 'admin.channel.exportConfig.unavailable' })
      return
    }
    if (!(blob instanceof Blob)) {
      setNotice({ tone: 'warning', messageKey: 'admin.channel.exportConfig.unavailable' })
      return
    }
    const url = device.download.createObjectUrl(blob)
    try {
      device.download.triggerDownload(url, 'channels.json')
    } finally {
      device.download.revokeObjectUrl(url)
    }
    setNotice({ tone: 'info', messageKey: 'admin.channel.exportConfig.done' })
  }, [device, ports])

  // 写轴：分类化回执归一为成功 / 失败 Notice；异常同样落失败回执，不抛给视图。
  const runWrite = useCallback(
    async (fn: () => Promise<AdminWriteResult>): Promise<boolean> => {
      setNotice(null)
      let result: AdminWriteResult
      try {
        result = await fn()
      } catch {
        setNotice({ tone: 'danger', messageKey: 'admin.redeem.notice.failed' })
        return false
      }
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.redeem.notice.disabled' })
        return true
      }
      setNotice({ tone: 'danger', messageKey: 'admin.redeem.notice.failed' })
      return false
    },
    [],
  )

  const openIntent = useCallback(
    (action: ConfigAction | ConfigRowAction, row: AdminRow | null) => {
      const intent = action.intent
      if (intent === undefined) return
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
        case 'exportPaymentOrders': {
          void runDirectExport((signal) => ports.exportPaymentOrdersCsv(signal), 'payment-orders.csv')
          return
        }
        case 'exportPaymentRuns': {
          void runDirectExport((signal) => ports.exportPaymentRunsCsv(signal), 'reconciliation-runs.csv')
          return
        }
        case 'exportPaymentItems': {
          // 明细导出需要选定批次 runId；页面级动作尚无行选择上下文，回退不可用提示。
          setNotice({ tone: 'warning', messageKey: 'admin.exportReconciliation.notice.unavailable' })
          return
        }
        case 'exportChannelsConfig': {
          void runConfigExport()
          return
        }
        case 'importChannelsConfig': {
          // 文件选择由视图层触发；这里只清瞬时状态，选中后调 importChannelsConfigFile。
          setNotice(null)
          return
        }
        case 'runPaymentReconciliation': {
          abortRef.current?.abort()
          abortRef.current = null
          setNotice(null)
          setReconcileDialog({
            day: previousBusinessDay(now()),
            dayError: null,
            submitting: false,
            error: null,
          })
          return
        }
        case 'queryPaymentOrder':
        case 'closePaymentOrder': {
          if (row === null) return
          clearTransient()
          setOrderDialog({ intent, row, submitting: false, error: null })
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
case 'createUserGroup':
        case 'editUserGroup':
          clearTransient()
          setGroupDialog({ intent, row, submitting: false })
          return
        case 'createChannel':
        case 'editChannel':
          clearTransient()
          setChannelDialog({ intent, row, submitting: false })
          return
        case 'createChannelModel':
        case 'editChannelModel':
          clearTransient()
          void loadProtocols()
          setChannelModelDialog({ intent, row, submitting: false })
          return
        case 'createLogicalModel':
        case 'editLogicalModel':
          clearTransient()
          setLogicalModelDialog({ intent, row, submitting: false })
          return
        case 'publishLogicalRevision': {
          if (row === null) return
          clearTransient()
          void loadProtocols()
          setPublishDialog({
            modelId: String(row.id),
            code: String(row.code ?? row.name ?? ''),
            // 协议 id 由装配层按 source_channel_model_id 从渠道模型目录解析后随行携带；
            // 无来源（渠道模型未关联 / 目录不可读）时省略，能力编辑器降级为 Textarea。
            ...(typeof row.protocolId === 'string' ? { protocolId: row.protocolId } : {}),
            submitting: false,
          })
          return
        }
        case 'closeAnnouncement':
        case 'deleteBanner':
        case 'deleteUserGroup':
        case 'deleteChannel':
        case 'deleteChannelModel':
        case 'archiveLogicalModel':
          if (row === null) return
          clearTransient()
          setConfirmState({ intent, row, submitting: false })
          return
        case 'createRedeemBatch':
          clearTransient()
          setCreateBatchDialog({ submitting: false, result: null })
          return
        case 'resolveBillingOrder': {
          if (row === null) return
          clearTransient()
          setResolveDialog({
            row,
            action: action.key === 'refund' ? 'refund' : 'settle',
            submitting: false,
            error: null,
          })
          return
        }
        case 'resolveBillingOrdersBatch':
          clearTransient()
          setBulkDialog({ action: 'settle', submitting: false, result: null, error: null })
          return
        case 'grantCredits':
          clearTransient()
          setGrantDialog({ submitting: false, error: null })
          return
        default:
          return
      }
    },
    [clearTransient, device, loadProtocols, now, ports, runConfigExport, runDirectExport],
  )

  const triggerAction = useCallback(
    (action: ConfigAction | ConfigRowAction, row?: AdminRow | null) => {
      if (('disabled' in action && action.disabled === true) || action.intent === undefined) return
      openIntent(action, row ?? null)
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

  const setReconcileDay = useCallback((day: string) => {
    setReconcileDialog((current) =>
      current === null ? current : { ...current, day, dayError: null, error: null },
    )
  }, [])

  const cancelDialog = useCallback(() => {
    abortRef.current?.abort()
    abortRef.current = null
    setDialog(null)
    setImportDialog(null)
    setAnnouncementDialog(null)
    setBannerDialog(null)
setGroupDialog(null)
    setChannelDialog(null)
    setChannelModelDialog(null)
    setLogicalModelDialog(null)
    setPublishDialog(null)
    setLogicDetailDialog(null)
    setConfirmState(null)
    setCreateBatchDialog(null)
    setReconcileDialog(null)
    setOrderDialog(null)
    setResolveDialog(null)
    setBulkDialog(null)
    setGrantDialog(null)
  }, [])

  const cancelImport = useCallback(() => {
    setImportDialog(null)
  }, [])

  const dismissNotice = useCallback(() => {
    setNotice(null)
  }, [])

  const toggleCandidate = useCallback((modelKey: string) => {
    setImportDialog((current) => {
      if (current === null) return current
      const selected = current.selected.includes(modelKey)
        ? current.selected.filter((key) => key !== modelKey)
        : [...current.selected, modelKey]
      return { ...current, selected, error: null }
    })
  }, [])

  // ── 渠道 / 模型写轴 ──────────────────────────────────────────────────────

  const runToggle = useCallback(
    async (row: AdminRow) => {
      const nextEnabled = row.status !== true
      const result = await ports.toggleChannelModel(String(row.id), nextEnabled)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.channel.toggle.done' })
        onReload?.()
      } else {
        setNotice({ tone: 'danger', messageKey: 'admin.channel.toggle.failed', detail: result.message })
      }
    },
    [ports, onReload],
  )

  const runProbe = useCallback(
    async (row: AdminRow) => {
      const probe: ProbeRow | null = await ports.probeChannelModel(String(row.id))
      if (probe === null) {
        setNotice({ tone: 'warning', messageKey: 'admin.channel.probe.unavailable' })
        return
      }
      if (probe.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.channel.probe.ok', detail: probe.detail })
      } else {
        setNotice({ tone: 'danger', messageKey: 'admin.channel.probe.failed', detail: probe.detail })
      }
    },
    [ports],
  )

  const runReorder = useCallback(
    async (row: AdminRow, rows: AdminRow[], delta: -1 | 1, target: 'channel' | 'model') => {
      // 模型列表是跨渠道快照（按渠道排序分组）；后端重排要求传入该渠道的全部模型 id，
      // 所以模型排序只在本行 channelId 的行内交换，不把其它渠道的行混进 ids。
      const scopedRows =
        target === 'channel'
          ? rows
          : rows.filter((entry) => String(entry.channelId ?? '') === String(row.channelId ?? ''))
      const ids = scopedRows.map((entry) => String(entry.id))
      const index = ids.indexOf(String(row.id))
      const swapIndex = index + delta
      if (index < 0 || swapIndex < 0 || swapIndex >= ids.length) return
      const current = ids[index]
      const neighbor = ids[swapIndex]
      if (current === undefined || neighbor === undefined) return
      ids[index] = neighbor
      ids[swapIndex] = current
      const result =
        target === 'channel'
          ? await ports.reorderChannels(ids)
          : await ports.reorderChannelModels(String(row.channelId ?? ''), ids)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.channel.reorder.done' })
        onReload?.()
      } else {
        setNotice({ tone: 'danger', messageKey: 'admin.channel.reorder.failed', detail: result.message })
      }
    },
    [ports, onReload],
  )

  const runFetch = useCallback(
    async (row: AdminRow) => {
      const candidates = await ports.fetchUpstreamModels(String(row.id))
      if (candidates === null) {
        setNotice({ tone: 'warning', messageKey: 'admin.channel.fetch.unavailable' })
        return
      }
      if (candidates.length === 0) {
        setNotice({ tone: 'warning', messageKey: 'admin.channel.fetch.empty' })
        return
      }
      setImportDialog({
        channelId: String(row.id),
        candidates,
        selected: candidates.map((candidate) => candidate.modelKey),
        submitting: false,
        error: null,
      })
    },
    [ports],
  )

  // ── 逻辑模型目录：路由 / 价格 SKU 冻结修订保护 ─────────────────────────────

  /**
   * 取当前详情弹窗的冻结 revision。路由 / SKU 只能挂在已发布修订上；
   * 未发布（revision 为 null）一律落 noRevision 提示且不发写请求。
   */
  const frozenRevisionId = useCallback((): string | null => {
    const revisionId = logicDetailDialog?.revisionId ?? null
    if (logicDetailDialog === null || revisionId === null) {
      setNotice({ tone: 'warning', messageKey: 'admin.logicalModel.notice.noRevision' })
      return null
    }
    return revisionId
  }, [logicDetailDialog])

  /** 打开路由 / SKU 详情：真实拉取 detail，revisionId 取 revision.id（冻结）。 */
  const openLogicDetail = useCallback(
    async (mode: 'routes' | 'skus', row: AdminRow): Promise<void> => {
      const modelId = String(row.id)
      const code = String(row.code ?? row.name ?? '')
      clearTransient()
      setNotice(null)
      setLogicDetailDialog({
        mode,
        modelId,
        code,
        revisionId: null,
        detail: null,
        loading: true,
        submitting: false,
      })
      let detail: LogicalModelDetailView | null
      try {
        detail = await ports.getLogicalModelDetail(modelId)
      } catch (err) {
        setLogicDetailDialog(null)
        setNotice({
          tone: 'danger',
          messageKey: 'admin.action.notice.failed',
          detail: formatFailure(failureOf(err)),
        })
        return
      }
      if (detail === null) {
        setLogicDetailDialog(null)
        setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed' })
        return
      }
      setLogicDetailDialog({
        mode,
        modelId,
        code,
        revisionId: detail.revision?.id ?? null,
        detail,
        loading: false,
        submitting: false,
      })
    },
    [clearTransient, ports],
  )

  /**
   * 路由 / SKU 写动作共用：revisionId 由冻结 revision 覆盖入参，避免视图传入过期 id；
   * 成功后重读 detail 刷新弹窗（revision 不变），失败保留弹窗 submitting:false。
   */
  const runLogicWrite = useCallback(
    async (
      fn: (revisionId: string) => Promise<AdminWriteResult>,
      doneKey: MessageKey,
    ): Promise<void> => {
      const revisionId = frozenRevisionId()
      if (revisionId === null || logicDetailDialog === null) return
      const current = logicDetailDialog
      setLogicDetailDialog({ ...current, submitting: true })
      let result: AdminWriteResult
      try {
        result = await fn(revisionId)
      } catch (err) {
        setLogicDetailDialog({ ...current, submitting: false })
        setNotice({
          tone: 'danger',
          messageKey: 'admin.action.notice.failed',
          detail: formatFailure(failureOf(err)),
        })
        return
      }
      if (!result.ok) {
        setLogicDetailDialog({ ...current, submitting: false })
        setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed', detail: result.message })
        return
      }
      setNotice({ tone: 'info', messageKey: doneKey })
      let detail: LogicalModelDetailView | null = null
      try {
        detail = await ports.getLogicalModelDetail(current.modelId)
      } catch {
        // 写已成功；刷新失败保留当前 detail，不伪造新数据。
      }
      setLogicDetailDialog({
        ...current,
        revisionId: detail === null ? current.revisionId : (detail.revision?.id ?? null),
        detail: detail ?? current.detail,
        loading: false,
        submitting: false,
      })
      onReload?.()
    },
    [frozenRevisionId, logicDetailDialog, ports, onReload],
  )

  const saveLogicRoute = useCallback(
    (input: LogicalRouteDraft) =>
      runLogicWrite(
        (revisionId) => ports.saveLogicalRoute({ ...input, logicalModelRevisionId: revisionId }),
        'admin.logicalModel.notice.saved',
      ),
    [ports, runLogicWrite],
  )

  const deleteLogicRoute = useCallback(
    (id: string) =>
      runLogicWrite(() => ports.deleteLogicalRoute(id), 'admin.logicalModel.notice.deleted'),
    [ports, runLogicWrite],
  )

  const saveLogicSku = useCallback(
    (input: LogicalPriceSKUDraft) =>
      runLogicWrite(
        (revisionId) =>
          ports.saveLogicalPriceSKU({ ...input, logicalModelRevisionId: revisionId }),
        'admin.logicalModel.notice.saved',
      ),
    [ports, runLogicWrite],
  )

  const deleteLogicSku = useCallback(
    (id: string) =>
      runLogicWrite(() => ports.deleteLogicalPriceSKU(id), 'admin.logicalModel.notice.deleted'),
    [ports, runLogicWrite],
  )

  const triggerRowAction = useCallback(
    (action: ConfigAction, row: AdminRow, rows: AdminRow[], target: 'channel' | 'model') => {
      if (('disabled' in action && action.disabled === true) || action.intent === undefined) return
      switch (action.intent) {
        case 'toggleChannelModel':
          void runToggle(row)
          return
        case 'probeChannelModel':
          void runProbe(row)
          return
        case 'reorderChannelUp':
          void runReorder(row, rows, -1, target)
          return
        case 'reorderChannelDown':
          void runReorder(row, rows, 1, target)
          return
        case 'fetchUpstream':
          void runFetch(row)
          return
case 'editChannel':
        case 'editChannelModel':
        case 'deleteChannel':
        case 'deleteChannelModel':
        case 'editLogicalModel':
        case 'archiveLogicalModel':
        case 'publishLogicalRevision':
        case 'resolveBillingOrder':
          openIntent(action, row)
          return
        case 'manageLogicalRoutes':
          void openLogicDetail('routes', row)
          return
        case 'manageLogicalSkus':
          void openLogicDetail('skus', row)
          return
        default:
          return
      }
    },
    [runToggle, runProbe, runReorder, runFetch, openIntent, openLogicDetail],
  )

  const confirmImport = useCallback(async () => {
    if (importDialog === null || importDialog.selected.length === 0) return
    const selected = importDialog.candidates.filter((candidate) =>
      importDialog.selected.includes(candidate.modelKey),
    )
    setImportDialog((current) =>
      current === null ? current : { ...current, submitting: true, error: null },
    )
    const result = await ports.importUpstreamModels(importDialog.channelId, selected)
    if (result.ok) {
      setImportDialog(null)
      setNotice({ tone: 'info', messageKey: 'admin.channel.import.done' })
      onReload?.()
    } else {
      setImportDialog((current) =>
        current === null ? current : { ...current, submitting: false, error: result.message },
      )
    }
  }, [importDialog, ports, onReload])

  // 渠道配置文件导入：把视图选中的 File 交给端口，按真实回执分类落 Notice；
  // 部分成功（有 errors）用 warning，全成功用 info，失败 / 异常保留真实 message。
  const importChannelsConfigFile = useCallback(
    async (file: File) => {
      setNotice(null)
      let result: Awaited<ReturnType<AdminPorts['importChannelsConfig']>>
      try {
        result = await ports.importChannelsConfig(file)
      } catch (error) {
        // 不吞掉异常详情：网络中断 / 解析失败的真实原因要让用户看到。
        setNotice({
          tone: 'danger',
          messageKey: 'admin.channel.importConfig.failed',
          detail: error instanceof Error ? error.message : String(error),
        })
        return
      }
      if (result.ok) {
        const failed = result.errors.length
        setNotice({
          tone: failed > 0 ? 'warning' : 'info',
          messageKey:
            failed > 0 ? 'admin.channel.importConfig.partial' : 'admin.channel.importConfig.done',
          params: {
            created: result.created.length,
            updated: result.updated.length,
            models: result.savedModels,
            tiers: result.savedTiers,
            failed,
          },
          // 部分成功时逐条展示后端带渠道/模型定位的失败原因。
          ...(failed > 0 ? { details: result.errors } : {}),
        })
        onReload?.()
      } else {
        setNotice({
          tone: 'danger',
          messageKey: 'admin.channel.importConfig.failed',
          detail: result.message,
        })
      }
    },
    [ports, onReload],
  )

  // ── 公告 / 横幅写轴 ──────────────────────────────────────────────────────

  /** 写结果 → Notice；成功后重读列表。 */
  const resolveWriteResult = useCallback(
    (intent: AdminActionIntent, result: AdminWriteResult, closeDialog: () => void) => {
      if (result.ok) {
        closeDialog()
        setNotice({ tone: 'info', messageKey: doneKeyForIntent(intent) })
        onReload?.()
        return
      }
      setNotice({
        tone: result.kind === 'unavailable' ? 'warning' : 'danger',
        messageKey:
          result.kind === 'unavailable'
            ? 'admin.action.notice.unavailable'
            : result.kind === 'conflict'
              ? 'admin.action.notice.conflict'
              : 'admin.action.notice.failed',
      })
    },
    [onReload],
  )

  // ── 逻辑模型目录：新建 / 编辑 / 发布修订 ────────────────────────────────────

  const submitLogicalModel = useCallback(
    async (input: LogicalModelDraft) => {
      if (logicalModelDialog === null) return
      const { intent, row } = logicalModelDialog
      setLogicalModelDialog({ ...logicalModelDialog, submitting: true })
      let result: AdminWriteResult
      try {
        result =
          row === null
            ? await ports.createLogicalModel(input)
            : await ports.updateLogicalModel(String(row.id), input)
      } catch (err) {
        setLogicalModelDialog({ ...logicalModelDialog, submitting: false })
        setNotice({
          tone: 'danger',
          messageKey: 'admin.action.notice.failed',
          detail: formatFailure(failureOf(err)),
        })
        return
      }
      if (!result.ok) setLogicalModelDialog({ ...logicalModelDialog, submitting: false })
      resolveWriteResult(intent, result, () => setLogicalModelDialog(null))
    },
    [logicalModelDialog, ports, resolveWriteResult],
  )

  const submitLogicalRevision = useCallback(
    async (input: LogicalRevisionDraft) => {
      if (publishDialog === null) return
      const { modelId } = publishDialog
      setPublishDialog({ ...publishDialog, submitting: true })
      let result: AdminWriteResult
      try {
        result = await ports.publishLogicalRevision(modelId, input)
      } catch (err) {
        setPublishDialog({ ...publishDialog, submitting: false })
        setNotice({
          tone: 'danger',
          messageKey: 'admin.action.notice.failed',
          detail: formatFailure(failureOf(err)),
        })
        return
      }
      if (!result.ok) setPublishDialog({ ...publishDialog, submitting: false })
      resolveWriteResult('publishLogicalRevision', result, () => setPublishDialog(null))
    },
    [publishDialog, ports, resolveWriteResult],
  )

  const cancelLogicDialog = useCallback(() => {
    setLogicalModelDialog(null)
    setPublishDialog(null)
    setLogicDetailDialog(null)
  }, [])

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
            : await ports.updateAnnouncement(String(row.id), input, rowRevision(row))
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
            : await ports.updateBanner(String(row.id), input, rowRevision(row))
      } catch {
        setBannerDialog({ ...bannerDialog, submitting: false })
        setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed' })
        return
      }
      resolveWriteResult(intent, result, () => setBannerDialog(null))
    },
    [bannerDialog, ports, resolveWriteResult],
  )

const submitGroup = useCallback(
    async (input: AdminUserGroupDraft) => {
      if (groupDialog === null) return
      const { intent: _intent, row } = groupDialog
      setGroupDialog({ ...groupDialog, submitting: true })
      let result: AdminActionResult
      try {
        result =
          row === null
            ? await ports.createUserGroup(input)
            : await ports.updateUserGroup(String(row.id), input)
      } catch {
        setGroupDialog({ ...groupDialog, submitting: false })
        setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed' })
        return
      }
      if (result.ok) {
        if (row !== null && input.channelIds !== undefined) {
          let grants: AdminActionResult
          try {
            grants = await ports.updateUserGroupChannels(String(row.id), input.channelIds)
          } catch {
            grants = { ok: false, kind: 'unknown', message: '' }
          }
          if (!grants.ok) {
            // 分组字段已落库；授权替换失败时保留弹窗（可重试 / 取消），不假报整体成功。
            setGroupDialog({ ...groupDialog, submitting: false })
            setNotice({
              tone: 'danger',
              messageKey: 'admin.group.notice.channelsFailed',
              detail: grants.message,
            })
            onReload?.()
            return
          }
        }
        setGroupDialog(null)
        setNotice({ tone: 'info', messageKey: 'admin.group.notice.done' })
        onReload?.()
        return
      }
      setGroupDialog({ ...groupDialog, submitting: false })
      setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed', detail: result.message })
    },
    [groupDialog, ports, onReload],
  )

  const submitChannel = useCallback(
    async (input: ChannelWriteInput) => {
      if (channelDialog === null) return
      const { intent, row } = channelDialog
      setChannelDialog({ ...channelDialog, submitting: true })
      let result: AdminWriteResult
      try {
        result =
          row === null
            ? await ports.createChannel(input)
            : await ports.updateChannel(String(row.id), input)
      } catch {
        setChannelDialog({ ...channelDialog, submitting: false })
        setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed' })
        return
      }
      resolveWriteResult(intent, result, () => setChannelDialog(null))
    },
    [channelDialog, ports, resolveWriteResult],
  )

  const submitChannelModel = useCallback(
    async (input: ChannelModelWriteInput) => {
      if (channelModelDialog === null) return
      const { intent, row } = channelModelDialog
      setChannelModelDialog({ ...channelModelDialog, submitting: true })
      let result: AdminWriteResult
      try {
        result =
          row === null
            ? await ports.createChannelModel(input)
            : await ports.updateChannelModel(String(row.id), input)
      } catch {
        setChannelModelDialog({ ...channelModelDialog, submitting: false })
        setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed' })
        return
      }
      resolveWriteResult(intent, result, () => setChannelModelDialog(null))
    },
    [channelModelDialog, ports, resolveWriteResult],
  )

  const confirmRowAction = useCallback(async () => {
    if (confirmState === null) return
    const { intent, row } = confirmState
    setConfirmState({ ...confirmState, submitting: true })
    if (intent === 'deleteUserGroup') {
      let result: AdminActionResult
      try {
        result = await ports.deleteUserGroup(String(row.id))
      } catch {
        setConfirmState({ ...confirmState, submitting: false })
        setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed' })
        return
      }
      if (result.ok) {
        setConfirmState(null)
        setNotice({ tone: 'info', messageKey: 'admin.group.notice.done' })
        onReload?.()
        return
      }
      setConfirmState({ ...confirmState, submitting: false })
      setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed', detail: result.message })
      return
    }
    if (intent === 'archiveLogicalModel') {
      let result: AdminWriteResult
      try {
        result = await ports.archiveLogicalModel(String(row.id))
      } catch (err) {
        setConfirmState({ ...confirmState, submitting: false })
        setNotice({
          tone: 'danger',
          messageKey: 'admin.action.notice.failed',
          detail: formatFailure(failureOf(err)),
        })
        return
      }
      if (result.ok) {
        setConfirmState(null)
        setNotice({ tone: 'info', messageKey: 'admin.logicalModel.notice.archived' })
        onReload?.()
        return
      }
      setConfirmState({ ...confirmState, submitting: false })
      setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed', detail: result.message })
      return
    }
    let result: AdminWriteResult
    try {
      switch (intent) {
        case 'closeAnnouncement':
          result = await ports.closeAnnouncement(String(row.id), rowRevision(row))
          break
        case 'deleteBanner':
          result = await ports.deleteBanner(String(row.id))
          break
        case 'deleteChannel':
          result = await ports.deleteChannel(String(row.id))
          break
        case 'deleteChannelModel':
          result = await ports.deleteChannelModel(String(row.id))
          break
      }
    } catch {
      setConfirmState({ ...confirmState, submitting: false })
      setNotice({ tone: 'danger', messageKey: 'admin.action.notice.failed' })
      return
    }
    resolveWriteResult(intent, result, () => setConfirmState(null))
  }, [confirmState, ports, resolveWriteResult, onReload])

  // ── 手动对账 / 查单 / 关单写轴 ───────────────────────────────────────────

  const confirmReconcile = useCallback(async () => {
    if (reconcileDialog === null) return
    const rawDay = reconcileDialog.day
    const day = rawDay.trim()
    const dayError = validateExportDay(day)
    if (dayError !== null) {
      setReconcileDialog((current) =>
        current === null
          ? current
          : { ...current, day: rawDay, dayError, submitting: false, error: null },
      )
      return
    }

    setNotice(null)
    setReconcileDialog((current) =>
      current === null
        ? current
        : { ...current, day, dayError: null, submitting: true, error: null },
    )

    let result: AdminPaymentReconcileResult
    try {
      result = await ports.runPaymentReconciliation(day)
    } catch (err) {
      const notice = writeFailureNotice('admin.reconcile.notice.failed', failureOf(err))
      setReconcileDialog((current) =>
        current === null
          ? current
          : { ...current, submitting: false, error: notice.detail ?? 'unknown' },
      )
      setNotice(notice)
      return
    }

    if (result.ok) {
      const report = result.report
      setReconcileDialog(null)
      setNotice({
        tone: 'info',
        messageKey: 'admin.reconcile.notice.done',
        params: {
          day: report.day,
          checked: report.checked,
          mismatched: report.mismatched,
          items: report.items.length,
        },
      })
      onReload?.()
      return
    }

    const notice = writeFailureNotice('admin.reconcile.notice.failed', result)
    setReconcileDialog((current) =>
      current === null
        ? current
        : { ...current, submitting: false, error: notice.detail ?? formatFailure(result) },
    )
    setNotice(notice)
  }, [onReload, ports, reconcileDialog])

  const confirmOrderAction = useCallback(async () => {
    if (orderDialog === null) return
    const { intent, row } = orderDialog
    const orderId = String(row.order ?? '').trim()
    if (orderId.length === 0) {
      const failure = { kind: 'invalid', message: '' }
      setOrderDialog((current) =>
        current === null
          ? current
          : { ...current, submitting: false, error: formatFailure(failure) },
      )
      setNotice(writeFailureNotice('admin.payment.notice.failed', failure))
      return
    }

    setNotice(null)
    setOrderDialog((current) =>
      current === null ? current : { ...current, submitting: true, error: null },
    )

    let result: AdminPaymentOrderResult
    try {
      result =
        intent === 'queryPaymentOrder'
          ? await ports.queryPaymentOrder(orderId)
          : await ports.closePaymentOrder(orderId)
    } catch (err) {
      const failure = failureOf(err)
      const notice = writeFailureNotice('admin.payment.notice.failed', failure)
      setOrderDialog((current) =>
        current === null
          ? current
          : { ...current, submitting: false, error: formatFailure(failure) },
      )
      setNotice(notice)
      return
    }

    if (!result.ok) {
      const notice = writeFailureNotice('admin.payment.notice.failed', result)
      setOrderDialog((current) =>
        current === null
          ? current
          : { ...current, submitting: false, error: formatFailure(result) },
      )
      setNotice(notice)
      return
    }

    const order = result.order
    setOrderDialog(null)
    if (intent === 'queryPaymentOrder') {
      setNotice({
        tone: 'info',
        messageKey: 'admin.payment.notice.queryDone',
        params: {
          order: order.id,
          status: order.status,
          paid: `${order.paidCents} ${order.currency}`.trim(),
        },
      })
    } else {
      setNotice({
        tone: 'info',
        messageKey: 'admin.payment.notice.closeDone',
        params: { order: order.id, status: order.status },
      })
    }
    onReload?.()
  }, [onReload, orderDialog, ports])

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

      let blob: Blob
      try {
        blob = await ports.exportPaymentReconciliationCsv(day, controller.signal)
      } catch (err) {
        if (controller.signal.aborted) return
        if (abortRef.current === controller) abortRef.current = null
        setDialog(null)
        setNotice(exportFailureNotice(err))
        return
      }
      if (controller.signal.aborted) return
      if (abortRef.current === controller) abortRef.current = null

      if (!(blob instanceof Blob)) {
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
      // 直接导出轴不打开对话框，dialog 不会携带这些 intent；分支仅为穷尽联合类型。
      case 'exportPaymentOrders':
      case 'exportPaymentRuns':
      case 'exportPaymentItems':
        return
      default: {
        const exhaustive: never = dialog.intent
        return exhaustive
      }
    }
  }, [confirmExportReconciliation, confirmTestEmail, dialog])

  const exportItems = useCallback(
    (runId: string) => {
      if (!runId) {
        setNotice({ tone: 'warning', messageKey: 'admin.exportReconciliation.notice.unavailable' })
        return
      }
      void runDirectExport(
        (signal) => ports.exportPaymentItemsCsv(runId, signal),
        `reconciliation-items-${runId}.csv`,
      )
    },
    [ports, runDirectExport],
  )

  const disableBatch = useCallback(
    (id: string, note?: string) => runWrite(() => ports.disableRedemptionBatch(id, note)),
    [ports, runWrite],
  )

  const disableCode = useCallback(
    (id: string, note?: string) => runWrite(() => ports.disableRedemptionCode(id, note)),
    [ports, runWrite],
  )

  const deleteResources = useCallback(
    async (ids: string[]): Promise<AdminDeleteSummary> => {
      if (ids.length === 0) {
        return { deleted: [], failed: [], referenced: [], references: [], referenceTotal: 0 }
      }
      return ports.deleteStorageResources(ids)
    },
    [ports],
  )

  // ── 兑换码批次 / 订单核对 / 手工调额写轴 ─────────────────────────────────────

  const submitCreateBatch = useCallback(
    async (draft: RedeemBatchDraft) => {
      setCreateBatchDialog((current) =>
        current === null ? current : { ...current, submitting: true, result: null },
      )
      let result: RedeemBatchCreateResult
      try {
        result = await ports.createRedeemBatch(draft)
      } catch {
        setCreateBatchDialog((current) =>
          current === null ? current : { ...current, submitting: false, result: null },
        )
        setNotice({ tone: 'danger', messageKey: 'admin.billing.notice.failed' })
        return
      }
      if (result.ok) {
        // 明文码仅在本次回执展示；关闭后不再回显、不进列表。
        setCreateBatchDialog({ submitting: false, result })
        onReload?.()
      } else {
        setCreateBatchDialog((current) =>
          current === null ? current : { ...current, submitting: false, result },
        )
        setNotice({ tone: 'danger', messageKey: 'admin.billing.notice.failed', detail: result.message })
      }
    },
    [ports, onReload],
  )

  const dismissCreateBatchResult = useCallback(() => {
    setCreateBatchDialog(null)
    onReload?.()
  }, [onReload])

  const submitResolve = useCallback(
    async (draft: BillingResolveDraft) => {
      setResolveDialog((current) =>
        current === null ? current : { ...current, submitting: true, error: null },
      )
      let result: AdminWriteResult
      try {
        result = await ports.resolveBillingOrder(draft)
      } catch {
        setResolveDialog((current) =>
          current === null ? current : { ...current, submitting: false, error: null },
        )
        setNotice({ tone: 'danger', messageKey: 'admin.billing.notice.failed' })
        return
      }
      if (result.ok) {
        setResolveDialog(null)
        setNotice({
          tone: 'info',
          messageKey:
            draft.action === 'refund'
              ? 'admin.billing.notice.refundDone'
              : 'admin.billing.notice.settleDone',
        })
        onReload?.()
      } else {
        setResolveDialog((current) =>
          current === null ? current : { ...current, submitting: false, error: result.message },
        )
        setNotice({ tone: 'danger', messageKey: 'admin.billing.notice.failed', detail: result.message })
      }
    },
    [ports, onReload],
  )

  const submitBulk = useCallback(
    async (items: BillingResolveDraft[]) => {
      setBulkDialog((current) =>
        current === null ? current : { ...current, submitting: true, result: null, error: null },
      )
      let result: BillingBulkResolveResult
      try {
        result = await ports.resolveBillingOrdersBatch(items)
      } catch {
        setBulkDialog((current) =>
          current === null ? current : { ...current, submitting: false, result: null, error: null },
        )
        setNotice({ tone: 'danger', messageKey: 'admin.billing.notice.failed' })
        return
      }
      setBulkDialog((current) =>
        current === null ? current : { ...current, submitting: false, result },
      )
      if (result.resolved > 0) {
        setNotice({
          tone: result.failedCount > 0 ? 'warning' : 'info',
          messageKey: 'admin.billing.notice.bulkDone',
        })
      } else {
        setNotice({ tone: 'danger', messageKey: 'admin.billing.notice.bulkFailed' })
      }
      onReload?.()
    },
    [ports, onReload],
  )

  const submitGrant = useCallback(
    async (draft: { userId: string; amountMicrocredits: number; memo?: string }) => {
      setGrantDialog((current) =>
        current === null ? current : { ...current, submitting: true, error: null },
      )
      let result: AdminWriteResult
      try {
        result = await ports.grantCredits(draft.userId, draft.amountMicrocredits, draft.memo)
      } catch {
        setGrantDialog((current) =>
          current === null ? current : { ...current, submitting: false, error: null },
        )
        setNotice({ tone: 'danger', messageKey: 'admin.billing.notice.failed' })
        return
      }
      if (result.ok) {
        setGrantDialog(null)
        setNotice({ tone: 'info', messageKey: 'admin.billing.notice.grantDone' })
        onReload?.()
      } else {
        setGrantDialog((current) =>
          current === null ? current : { ...current, submitting: false, error: result.message },
        )
        setNotice({ tone: 'danger', messageKey: 'admin.billing.notice.failed', detail: result.message })
      }
    },
    [ports, onReload],
  )

  // 发布目标能力规格纯查表；渲染期求值，无 t() 模块级调用。
  const publishCapabilitySpec = capabilityOf(protocols, publishDialog?.protocolId)

  return {
    dialog,
    importDialog,
    announcementDialog,
    bannerDialog,
groupDialog,
    channelDialog,
    channelModelDialog,
    logicalModelDialog,
    publishDialog,
    protocols,
    publishCapabilitySpec,
    logicDetailDialog,
    confirmState,
    createBatchDialog,
    reconcileDialog,
    orderDialog,
    resolveDialog,
    bulkDialog,
    grantDialog,
    notice,
    triggerAction,
    triggerRowAction,
    setDialogDay,
    setDialogRecipient,
    setReconcileDay,
    confirmDialog,
    confirmReconcile,
    confirmOrderAction,
    cancelDialog,
    toggleCandidate,
    confirmImport,
    cancelImport,
    submitAnnouncement,
    submitBanner,
submitGroup,
    submitChannel,
    submitChannelModel,
    submitLogicalModel,
    submitLogicalRevision,
    openLogicDetail,
    saveLogicRoute,
    deleteLogicRoute,
    saveLogicSku,
    deleteLogicSku,
    cancelLogicDialog,
    confirmRowAction,
    dismissNotice,
    exportItems,
    importChannelsConfigFile,
    disableBatch,
    disableCode,
    deleteResources,
    submitCreateBatch,
    dismissCreateBatchResult,
    submitResolve,
    submitBulk,
    submitGrant,
  }
}
