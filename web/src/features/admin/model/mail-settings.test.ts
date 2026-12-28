import { describe, expect, test } from 'bun:test'
import {
  domainsToPolicyValue,
  domainsToTextarea,
  mailDraftFromRecord,
  mailSettingsChanges,
  smtpDraftOf,
  validateMailSettingsDraft,
  type MailSettingsDraft,
} from './mail-settings'

const BASE: MailSettingsDraft = {
  enabled: true,
  host: 'smtp.example.com',
  port: 587,
  username: 'mailer@example.com',
  password: '',
  encryption: 'starttls',
  fromEmail: 'noreply@example.com',
  fromName: 'Example',
  allowedDomains: 'gmail.com\n163.com',
}

describe('mail-settings 草稿投影与校验', () => {
  test('从后端读投影构造草稿：逗号策略值转 textarea 每行一个域名，密码不回显', () => {
    const draft = mailDraftFromRecord(
      {
        enabled: true,
        host: 'smtp.example.com',
        port: 587,
        username: 'mailer@example.com',
        encryption: 'tls',
        fromEmail: 'noreply@example.com',
        fromName: 'Example',
        hasPassword: true,
        updatedAt: '2026-12-28T00:00:00Z',
      },
      { allowedDomains: '@Gmail.com, 163.com., 163.com, ' },
    )
    expect(draft.allowedDomains).toBe('gmail.com\n163.com')
    expect(draft.password).toBe('')
    expect(draft.encryption).toBe('tls')
    expect(domainsToPolicyValue(draft.allowedDomains)).toBe('gmail.com, 163.com')
    expect(domainsToTextarea(null)).toBe('')
  })

  test('变更判定分轴返回；密码留空不计 dirty，输入密码计入 SMTP 变更', () => {
    expect(mailSettingsChanges(BASE, BASE)).toEqual({ smtp: false, domains: false, any: false })
    expect(mailSettingsChanges({ ...BASE, password: '' }, BASE).any).toBe(false)
    expect(mailSettingsChanges({ ...BASE, password: 'new-secret' }, BASE)).toEqual({
      smtp: true,
      domains: false,
      any: true,
    })
    expect(mailSettingsChanges({ ...BASE, allowedDomains: 'gmail.com\nqq.com' }, BASE)).toEqual({
      smtp: false,
      domains: true,
      any: true,
    })
    expect(smtpDraftOf({ ...BASE, port: null }).port).toBe(587)
  })

  test('启用时校验 SMTP 必填、端口范围、发件邮箱与发件人名称', () => {
    expect(validateMailSettingsDraft(BASE)).toEqual({ ok: true })
    expect(validateMailSettingsDraft({ ...BASE, host: '' })).toEqual({
      ok: false,
      code: 'smtp_required',
    })
    expect(validateMailSettingsDraft({ ...BASE, port: 0 })).toEqual({
      ok: false,
      code: 'invalid_port',
    })
    expect(validateMailSettingsDraft({ ...BASE, port: 70000 })).toEqual({
      ok: false,
      code: 'invalid_port',
    })
    expect(validateMailSettingsDraft({ ...BASE, fromEmail: 'not-an-email' })).toEqual({
      ok: false,
      code: 'invalid_from_email',
    })
    expect(validateMailSettingsDraft({ ...BASE, fromName: 'A\nB' })).toEqual({
      ok: false,
      code: 'invalid_from_name',
    })
  })

  test('关闭时跳过 SMTP 校验，但域名白名单仍按老仓正则校验并报出首个非法域名', () => {
    const disabled: MailSettingsDraft = { ...BASE, enabled: false, host: '', fromEmail: '' }
    expect(validateMailSettingsDraft(disabled)).toEqual({ ok: true })
    expect(validateMailSettingsDraft({ ...disabled, allowedDomains: 'gmail.com\nbad_domain' })).toEqual({
      ok: false,
      code: 'invalid_domain',
      domain: 'bad_domain',
    })
    expect(validateMailSettingsDraft({ ...BASE, allowedDomains: '@Gmail.com, 163.com., gmail.com' })).toEqual({
      ok: true,
    })
  })
})
