/**
 * 轴：邮件配置与投递。
 *
 * 归属：mail 能力包（SMTP 配置、测试投递、投递日志 email_logs）。
 *
 * 归属判定：SMTP 配置、测试投递与投递日志同属 mail 能力包自有的配置与投递事实；投递日志归 mail 能力包写，不属审计台账。
 *
 * 可用性表达：配置读轴未接通返回 MailUnavailable（null），不当作「没有配置」；投递日志列表读轴失败抛错。
 *
 * 失败语义：写轴返回分类化回执 AdminWriteResult；配置读轴 null = 不可用。
 */

import type {
  AdminEmailLogQuery,
  AdminListPage,
  AdminRow,
} from '../types'
import type {
  AdminWriteResult,
} from './shared'

/** 邮件轴的「未接通」值：null（不是「没有配置」）。 */
export type MailUnavailable = null

/** 邮件配置与投递轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface MailPorts {
  getEmailConfig(): Promise<AdminRow | MailUnavailable>
  saveEmailConfig(draft: AdminRow): Promise<AdminWriteResult>
  sendTestEmail(recipient: string, signal?: AbortSignal): Promise<AdminWriteResult>
  listEmailLogs(query?: AdminEmailLogQuery): Promise<AdminListPage<AdminRow>>
}
