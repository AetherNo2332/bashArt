/**
 * 访问 / 登录 / 协议设置面的纯校验与归一化（S3 / S4 / S7）。
 *
 * 口径对齐后端 identity / policysettings：
 * - Linux.do 仅 `enabled=true` 时四 URL 非空；关闭允许残缺（S3 分层校验）；
 * - 协议标题 ≤60 / 正文 ≤20000 runes（identity api 常量，前端镜像）；
 * - 邮箱白名单归一化：分隔符切分、小写、去 @、去尾点、去空去重（匹配语义「精确 + 父域后缀」
 *   归后端，前端只做归一，不在此重写匹配规则）。
 *
 * 错误以分类码返回，文案由渲染层取 i18n；本文件不拼译文。
 */

import { runeCount } from './announcement-validation'

/** 协议标题上限（runes，后端 `AgreementMaxTitleRunes`）。 */
export const AGREEMENT_TITLE_MAX_RUNES = 60
/** 协议正文上限（runes，后端 `AgreementMaxContentRunes`）。 */
export const AGREEMENT_CONTENT_MAX_RUNES = 20000

// ---------------------------------------------------------------------------
// Linux.do 条件必填与 URL 形状
// ---------------------------------------------------------------------------

/** Linux.do 四 URL 槽位。 */
export interface LinuxdoUrlDraft {
  authorizationUrl: string
  tokenUrl: string
  userInfoUrl: string
  redirectUrl: string
}

/** Linux.do 字段错误码。 */
export type LinuxdoFieldError = 'required' | 'invalid_scheme'

/** Linux.do 校验结果：字段 key → 错误码；空对象表示通过。 */
export type LinuxdoDraftErrors = Partial<Record<keyof LinuxdoUrlDraft, LinuxdoFieldError>>

/** 回环豁免：仅回调地址允许 http 回环地址（127.0.0.1 / localhost），其余三 URL 强制 https。 */
function isLoopbackHttp(url: string): boolean {
  let parsed: URL
  try {
    parsed = new URL(url)
  } catch {
    return false
  }
  if (parsed.protocol !== 'http:') return false
  return parsed.hostname === '127.0.0.1' || parsed.hostname === 'localhost'
}

function httpsOrLoopbackRedirect(url: string, allowLoopback: boolean): boolean {
  let parsed: URL
  try {
    parsed = new URL(url)
  } catch {
    return false
  }
  if (parsed.protocol === 'https:') return true
  return allowLoopback && isLoopbackHttp(url)
}

/**
 * 校验 Linux.do 草稿。`enabled=false` 时四 URL 不做必填 / scheme 校验（允许残缺）。
 * 开启时：authorization / token / userInfo 强制 https；redirect 允许 https 或 http 回环。
 */
export function validateLinuxdoDraft(enabled: boolean, urls: LinuxdoUrlDraft): LinuxdoDraftErrors {
  const errors: LinuxdoDraftErrors = {}
  if (!enabled) return errors

  const entries: Array<{ key: keyof LinuxdoUrlDraft; value: string; allowLoopback: boolean }> = [
    { key: 'authorizationUrl', value: urls.authorizationUrl, allowLoopback: false },
    { key: 'tokenUrl', value: urls.tokenUrl, allowLoopback: false },
    { key: 'userInfoUrl', value: urls.userInfoUrl, allowLoopback: false },
    { key: 'redirectUrl', value: urls.redirectUrl, allowLoopback: true },
  ]

  for (const entry of entries) {
    const trimmed = entry.value.trim()
    if (trimmed === '') {
      errors[entry.key] = 'required'
      continue
    }
    if (!httpsOrLoopbackRedirect(trimmed, entry.allowLoopback)) {
      errors[entry.key] = 'invalid_scheme'
    }
  }

  return errors
}

/** 授权范围归一化：空白切分、去空、去重、单空格 join（后端身份侧同口径）。 */
export function normalizeScopes(raw: string): string {
  const parts = raw
    .split(/[\s,，;；]+/)
    .map((part) => part.trim())
    .filter((part) => part.length > 0)
  return [...new Set(parts)].join(' ')
}

// ---------------------------------------------------------------------------
// 协议文本上限
// ---------------------------------------------------------------------------

/** 协议草稿字段错误码。 */
export type AgreementFieldError = 'too_long'

/** 协议草稿校验结果：`title` / `content` → 错误码；空对象表示通过。 */
export type AgreementDraftErrors = Partial<Record<'title' | 'content', AgreementFieldError>>

/** 校验协议标题 / 正文字数上限；空文本不拒绝（后端空文本可接受）。 */
export function validateAgreementDraft(title: string, content: string): AgreementDraftErrors {
  const errors: AgreementDraftErrors = {}
  if (runeCount(title) > AGREEMENT_TITLE_MAX_RUNES) errors.title = 'too_long'
  if (runeCount(content) > AGREEMENT_CONTENT_MAX_RUNES) errors.content = 'too_long'
  return errors
}

// ---------------------------------------------------------------------------
// 邮箱域名白名单归一化
// ---------------------------------------------------------------------------

/** 白名单分隔符：中英文逗号 / 分号 / 空白 / 换行（S7）。 */
const WHITELIST_SPLIT = /[,，;；\s\n]+/

/**
 * 归一化邮箱域名白名单：切分、trim、小写、去前导 `@`、去尾点、去空去重。
 * 输入为原始多值文本；输出为归一后的域名列表（供渲染回显与提交前预检）。
 */
export function normalizeEmailWhitelist(raw: string): string[] {
  const parts = raw
    .split(WHITELIST_SPLIT)
    .map((part) => part.trim().toLowerCase())
    .map((part) => part.replace(/^@/, ''))
    .map((part) => part.replace(/\.+$/, ''))
    .filter((part) => part.length > 0)
  return [...new Set(parts)]
}

// ---------------------------------------------------------------------------
// 购买链接（A3：仅 https）
// ---------------------------------------------------------------------------

/** 购买链接错误码：空串放行；非 https 拒绝。 */
export type PurchaseLinkError = 'invalid_scheme'

/** 校验外观购买链接；空串表示未配置，放行。 */
export function validatePurchaseLink(link: string): PurchaseLinkError | null {
  const trimmed = link.trim()
  if (trimmed === '') return null
  let parsed: URL
  try {
    parsed = new URL(trimmed)
  } catch {
    return 'invalid_scheme'
  }
  if (parsed.protocol !== 'https:') return 'invalid_scheme'
  return null
}
