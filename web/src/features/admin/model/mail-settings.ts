/**
 * 邮件设置页（对齐老仓 `/admin/settings/email` 单页）的草稿投影、校验与 dirty 判定。
 *
 * 一页两写轴，均为真实后端能力，不做本地假成功：
 * - SMTP / 账户安全邮件开关：`capability/mail` 的 `GET/PATCH /admin/settings/email`；
 * - 注册邮箱域名白名单：policysettings 的 `email_domain_whitelist` 键（revision CAS）。
 *
 * 域名归一化复用 `access-validation.normalizeEmailWhitelist`（唯一真源），
 * 本文件只表达邮件设置页的草稿形状、条件校验与变更判定，不拼译文。
 */

import { normalizeEmailWhitelist } from './access-validation'
import type { AdminRow } from './types'

/** 注册域名白名单的策略键（owner=mail，存储真源=policysettings 同名键）。 */
export const MAIL_DOMAINS_POLICY_KEY = 'email_domain_whitelist'

/** 邮件设置页草稿：文本框内域名按行分隔（与老仓 textarea 对齐）。 */
export interface MailSettingsDraft {
  enabled: boolean
  host: string
  port: number | null
  username: string
  password: string
  encryption: string
  fromEmail: string
  fromName: string
  allowedDomains: string
}

/** SMTP 写轴字段（不含域名白名单）。 */
export interface MailSmtpDraft extends Omit<MailSettingsDraft, 'allowedDomains' | 'port'> {
  port: number
}

/** 邮件设置页校验错误码；`invalid_domain` 附首个非法域名供渲染层插值。 */
export type MailSettingsErrorCode =
  | 'smtp_required'
  | 'invalid_port'
  | 'invalid_from_email'
  | 'invalid_from_name'
  | 'invalid_domain'

export type MailSettingsValidation =
  | { ok: true }
  | { ok: false; code: MailSettingsErrorCode; domain?: string }

/** 邮箱格式预检（与老仓同口径）。 */
const EMAIL_RE = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
/** 单个域名形状预检（与老仓 `invalidDomain` 同口径）。 */
const DOMAIN_RE = /^(?=.{1,253}$)(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/

/** 逗号分隔的策略值 → textarea 每行一个域名。 */
export function domainsToTextarea(value: unknown): string {
  if (typeof value !== 'string') return ''
  return normalizeEmailWhitelist(value).join('\n')
}

/** textarea 每行一个域名 → 策略键逗号分隔字符串（归一化、去重）。 */
export function domainsToPolicyValue(raw: string): string {
  return normalizeEmailWhitelist(raw).join(', ')
}

/** 从后端读投影构造草稿；`domainsRow` 为 `getPolicySetting('email_domain_whitelist')` 行。 */
export function mailDraftFromRecord(record: AdminRow | null, domainsRow: AdminRow | null): MailSettingsDraft {
  return {
    enabled: record?.enabled === true,
    host: typeof record?.host === 'string' ? record.host : '',
    port: typeof record?.port === 'number' ? record.port : null,
    username: typeof record?.username === 'string' ? record.username : '',
    password: '',
    encryption: typeof record?.encryption === 'string' ? record.encryption : 'starttls',
    fromEmail: typeof record?.fromEmail === 'string' ? record.fromEmail : '',
    fromName: typeof record?.fromName === 'string' ? record.fromName : '',
    allowedDomains: domainsToTextarea(domainsRow?.allowedDomains),
  }
}

/** 提取 SMTP 写轴草稿；密码留空表示保留服务端已存凭证。 */
export function smtpDraftOf(draft: MailSettingsDraft): MailSmtpDraft {
  return {
    enabled: draft.enabled,
    host: draft.host.trim(),
    port: typeof draft.port === 'number' ? draft.port : 587,
    username: draft.username.trim(),
    password: draft.password.trim(),
    encryption: draft.encryption === 'tls' || draft.encryption === 'none' ? draft.encryption : 'starttls',
    fromEmail: draft.fromEmail.trim().toLowerCase(),
    fromName: draft.fromName.trim(),
  }
}

/**
 * 草稿相对基线的变更判定：分轴返回，便于保存时只写真实发生变化的轴。
 * `kind: 'password'` 语义同通用表单：留空表示保留既有凭证，不计 dirty。
 */
export function mailSettingsChanges(
  draft: MailSettingsDraft,
  baseline: MailSettingsDraft,
): { smtp: boolean; domains: boolean; any: boolean } {
  const next = smtpDraftOf(draft)
  const prev = smtpDraftOf(baseline)
  const smtp =
    next.enabled !== prev.enabled ||
    next.host !== prev.host ||
    next.port !== prev.port ||
    next.username !== prev.username ||
    next.encryption !== prev.encryption ||
    next.fromEmail !== prev.fromEmail ||
    next.fromName !== prev.fromName ||
    next.password.length > 0
  const domains = domainsToPolicyValue(draft.allowedDomains) !== domainsToPolicyValue(baseline.allowedDomains)
  return { smtp, domains, any: smtp || domains }
}

/**
 * 校验草稿。关闭时仅校验域名白名单（与老仓一致：域名准入不随安全邮件开关隐藏）；
 * 开启时要求 SMTP 主机、端口（1..65535）、发件邮箱，并校验发件人名称不含换行。
 */
export function validateMailSettingsDraft(draft: MailSettingsDraft): MailSettingsValidation {
  const smtp = smtpDraftOf(draft)
  if (smtp.enabled) {
    if (!smtp.host || !smtp.fromEmail) return { ok: false, code: 'smtp_required' }
    if (smtp.port < 1 || smtp.port > 65535) return { ok: false, code: 'invalid_port' }
    if (!EMAIL_RE.test(smtp.fromEmail)) return { ok: false, code: 'invalid_from_email' }
    if (/[\r\n]/.test(draft.fromName)) return { ok: false, code: 'invalid_from_name' }
  }
  const invalid = normalizeEmailWhitelist(draft.allowedDomains).find((domain) => !DOMAIN_RE.test(domain))
  if (invalid !== undefined) return { ok: false, code: 'invalid_domain', domain: invalid }
  return { ok: true }
}
