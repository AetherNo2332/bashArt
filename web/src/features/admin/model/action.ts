import type { AdminRow, ConfigAction } from './types'

/**
 * admin 配置动作的纯函数辅助：日期校验 / 业务日推导 / 下载文件名 / 动作可用性。
 * 不含 React / IO；文案与提示由渲染层按错误码取 i18n。
 */

/** 导出对账 CSV 的日期错误码。 */
export type ExportDayError = 'empty' | 'invalid'

const DAY_PATTERN = /^(\d{4})-(\d{2})-(\d{2})$/

/** 校验业务日 `YYYY-MM-DD`：空 → empty；格式或日历非法 → invalid；合法返回 null。 */
export function validateExportDay(day: string): ExportDayError | null {
  const trimmed = day.trim()
  if (trimmed.length === 0) return 'empty'
  const match = DAY_PATTERN.exec(trimmed)
  if (match === null) return 'invalid'
  const year = Number(match[1])
  const month = Number(match[2])
  const dayOfMonth = Number(match[3])
  if (month < 1 || month > 12 || dayOfMonth < 1 || dayOfMonth > 31) return 'invalid'
  const date = new Date(Date.UTC(year, month - 1, dayOfMonth))
  if (
    date.getUTCFullYear() !== year ||
    date.getUTCMonth() !== month - 1 ||
    date.getUTCDate() !== dayOfMonth
  ) {
    return 'invalid'
  }
  return null
}

/** 本地时区日期格式化为 `YYYY-MM-DD`。 */
export function formatLocalDay(date: Date): string {
  const year = String(date.getFullYear()).padStart(4, '0')
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

/** 默认业务日：昨天（T+1 对账口径），按本地时区计算。 */
export function previousBusinessDay(nowMs: number): string {
  const date = new Date(nowMs)
  date.setDate(date.getDate() - 1)
  return formatLocalDay(date)
}

/** 对账 CSV 下载文件名：`reconciliation-<day>.csv`。 */
export function exportReconciliationFilename(day: string): string {
  return `reconciliation-${day.trim()}.csv`
}

/** 测试邮件收件人错误码：空 → empty；地址形状由后端校验。 */
export type TestRecipientError = 'empty'

/** 校验测试邮件收件人：空 → empty；非空返回 null（地址合法性由后端裁决）。 */
export function validateTestRecipient(recipient: string): TestRecipientError | null {
  if (recipient.trim().length === 0) return 'empty'
  return null
}

/**
 * 动作是否禁用：未声明 intent 的存量占位动作保持禁用（消除"可点无响应"），
 * 声明禁用或端口不可用时同样禁用。
 */
export function actionDisabled(action: ConfigAction, unavailable: boolean): boolean {
  return unavailable || action.disabled === true || action.intent === undefined
}

/**
 * 行内实体版本（乐观锁 expected_revision 的回传值）。
 * 公告 / 横幅行由 adapter 从服务端 wire 投影并保留 revision；缺失或非数值归 0，
 * 由后端按非正 expected_revision 拒绝，不在前端伪造一个版本。
 */
export function rowRevision(row: AdminRow): number {
  const raw = row.revision
  if (typeof raw === 'number' && Number.isFinite(raw)) return raw
  if (typeof raw === 'string' && raw.trim() !== '') {
    const parsed = Number(raw)
    if (Number.isFinite(parsed)) return parsed
  }
  return 0
}

/** 归一化后的分类化失败事实（供纯展示格式化，不参与业务分支）。 */
export interface FailureSummary {
  kind: string
  message: string
  status: number
  code: string
}

/**
 * 把端口抛出 / 返回的分类化失败归一为可判别摘要。
 * 只读取 `kind` / `message` / `status` / `code` 字段，不按 message 字符串猜分类。
 */
export function failureOf(error: unknown): FailureSummary {
  if (typeof error === 'object' && error !== null) {
    const record = error as Record<string, unknown>
    const kind =
      typeof record.kind === 'string' && record.kind.trim().length > 0
        ? record.kind.trim()
        : error instanceof Error && error.name === 'AbortError'
          ? 'aborted'
          : 'unknown'
    const message =
      typeof record.message === 'string'
        ? record.message
        : error instanceof Error
          ? error.message
          : ''
    const status = typeof record.status === 'number' ? record.status : 0
    const code = typeof record.code === 'string' ? record.code : ''
    return { kind, message, status, code }
  }
  if (typeof error === 'string') return { kind: 'unknown', message: error, status: 0, code: '' }
  return { kind: 'unknown', message: '', status: 0, code: '' }
}

/** 失败摘要 → 展示用明细（`kind: message`；无 message 时只保留 kind）。 */
export function formatFailure(failure: { kind: string; message?: string }): string {
  const kind = failure.kind.trim().length > 0 ? failure.kind.trim() : 'unknown'
  const message = (failure.message ?? '').trim()
  return message.length > 0 ? `${kind}: ${message}` : kind
}
