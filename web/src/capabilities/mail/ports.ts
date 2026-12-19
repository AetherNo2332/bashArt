/**
 * mail 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 */

import type { EmailLogPage, EmailLogQuery, MailConfig, MailConfigDraft } from './contracts'

/**
 * 管理面轴：后台读写 SMTP 配置、发送测试信、读取投递日志。
 *
 * 缺省语义（与后端 `GetAdminConfig` 一致）：尚无配置是“数据缺失”而不是失败——
 * `getConfig` 在 404 / 缺失时解析为 `null`；其余失败抛分类化 `MailError`。
 */
export interface MailAdminPort {
  /** 读取后台配置；未设置（404 / 缺失）返回 `null`。 */
  getConfig(signal?: AbortSignal): Promise<MailConfig | null>

  /** 保存配置；`password` 留空保留已存凭证；返回保存后的无凭证投影。 */
  saveConfig(draft: MailConfigDraft, signal?: AbortSignal): Promise<MailConfig>

  /** 向指定收件人发送一封测试邮件；经真实 transport 投递并记录日志。 */
  sendTestEmail(recipient: string, signal?: AbortSignal): Promise<{ sent: true }>

  /** 读取投递日志一页，含最近 24h 状态计数。 */
  listLogs(query: EmailLogQuery, signal?: AbortSignal): Promise<EmailLogPage>
}
