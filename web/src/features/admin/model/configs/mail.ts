import type { AdminNavConfig, ConfigField } from '../types'
import { COL_DURATION, COL_KIND, COL_RECIPIENT, COL_SMTP_HOST, COL_STAGE, COL_STATUS, COL_TIME } from './columns'

/** M 组（邮件服务）：邮件设置、邮件日志。 */

/**
 * 邮件设置页字段（对齐老仓 `/admin/settings/email` 单页：账户安全邮件开关、
 * SMTP 连接与发件身份、注册域名白名单）。
 * 前 8 项属 `capability/mail` 的 `GET/PATCH /admin/settings/email`；
 * `allowedDomains` 存储真源为 policysettings 的 `email_domain_whitelist` 键，
 * 由装配层读 / CAS 写逗号分隔域名清单，同页统一保存动作提交两处真实写轴。
 */
const EMAIL_FIELDS: readonly ConfigField[] = [
  { key: 'enabled', labelKey: 'admin.field.mailEnabled', kind: 'switch' },
  { key: 'host', labelKey: 'admin.field.smtpHost', kind: 'text', required: true, placeholderKey: 'admin.field.smtpHost.placeholder' },
  { key: 'port', labelKey: 'admin.field.smtpPort', kind: 'number', min: 1, max: 65535 },
  { key: 'username', labelKey: 'admin.field.smtpUser', kind: 'text', placeholderKey: 'admin.field.smtpUser.placeholder' },
  { key: 'password', labelKey: 'admin.field.smtpPassword', kind: 'password', placeholderKey: 'admin.field.smtpPassword.placeholder' },
  {
    key: 'encryption',
    labelKey: 'admin.field.mailEncryption',
    kind: 'select',
    options: [
      { value: 'none', labelKey: 'admin.mail.encryption.none' },
      { value: 'starttls', labelKey: 'admin.mail.encryption.starttls' },
      { value: 'tls', labelKey: 'admin.mail.encryption.tls' },
    ],
  },
  { key: 'fromEmail', labelKey: 'admin.field.sender', kind: 'text', placeholderKey: 'admin.field.sender.placeholder' },
  { key: 'fromName', labelKey: 'admin.field.mailFromName', kind: 'text', placeholderKey: 'admin.field.mailFromName.placeholder' },
  {
    key: 'allowedDomains',
    labelKey: 'admin.field.allowedDomains',
    kind: 'textarea',
    policyKey: 'email_domain_whitelist',
    placeholderKey: 'admin.field.allowedDomains.placeholder',
    hintKey: 'admin.field.allowedDomains.hint',
  },
]

export const MAIL_CONFIGS: readonly AdminNavConfig[] = [
  // ── M 邮件服务 ────────────────────────────────────────────────────────────
  {
    id: 'mail-settings',
    group: 'M',
    route: '/admin/mail/settings',
    titleKey: 'admin.config.mail-settings.title',
    descriptionKey: 'admin.config.mail-settings.description',
    kind: 'form',
    port: 'getEmailConfig',
    fields: EMAIL_FIELDS,
    actions: [
      { key: 'save', labelKey: 'admin.common.save', variant: 'default' },
      { key: 'test', labelKey: 'admin.action.testMail', variant: 'outline', intent: 'sendTestEmail' },
    ],
  },
  {
    id: 'mail-logs',
    group: 'M',
    route: '/admin/mail/logs',
    titleKey: 'admin.config.email-logs.title',
    descriptionKey: 'admin.config.email-logs.description',
    kind: 'list',
    port: 'listEmailLogs',
    columns: [
      COL_RECIPIENT,
      COL_KIND,
      COL_STATUS,
      COL_STAGE,
      COL_DURATION,
      COL_SMTP_HOST,
      COL_TIME,
    ],
    defaultPageSize: 20,
    filters: [
      {
        key: 'keyword',
        labelKey: 'admin.column.keyword',
        kind: 'text',
        paramKey: 'keyword',
        placeholderKey: 'admin.column.keyword',
      },
      {
        key: 'status',
        labelKey: 'admin.column.status',
        kind: 'select',
        paramKey: 'status',
        options: [
          { value: 'sent', labelKey: 'admin.mail.stats.sent' },
          { value: 'failed', labelKey: 'admin.mail.stats.failed' },
          { value: 'skipped', labelKey: 'admin.mail.stats.skipped' },
        ],
      },
    ],
  },
]
