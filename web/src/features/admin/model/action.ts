import type { ConfigAction } from './types'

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