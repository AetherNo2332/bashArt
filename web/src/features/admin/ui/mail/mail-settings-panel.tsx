import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Notice, type NoticeTone } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Tag, type TagTone } from '@/shared/ui/tag'
import { Textarea } from '@/shared/ui/textarea'
import { useLeaveGuard } from '@/shared/hooks/use-leave-guard'
import type { AdminConfigData } from '../../hooks/use-admin-data'
import { useAdminAction } from '../../hooks/use-admin-action'
import type { AdminPorts } from '../../model/ports'
import type { AdminConfig, AdminRow, ConfigField } from '../../model/types'
import {
  MAIL_DOMAINS_POLICY_KEY,
  domainsToPolicyValue,
  mailDraftFromRecord,
  mailSettingsChanges,
  smtpDraftOf,
  validateMailSettingsDraft,
  type MailSettingsDraft,
  type MailSettingsErrorCode,
} from '../../model/mail-settings'
import { TestEmailDialog } from '../test-email-dialog'

/**
 * 邮件设置面板：前端布局与行为对齐老仓 `/admin/settings/email` 单页，
 * 域名准入并入同一页（老仓第 3 节），一次「保存设置」提交两处真实写轴：
 * SMTP 配置走 `capability/mail` 的 PATCH，域名白名单走 policysettings 单键 CAS。
 * 后端契约与存储真源不变；本地只持草稿投影，不造假成功回执。
 */

const ERROR_MESSAGE_KEYS: Record<MailSettingsErrorCode, MessageKey> = {
  smtp_required: 'admin.mail.settings.error.smtpRequired',
  invalid_port: 'admin.mail.settings.error.invalidPort',
  invalid_from_email: 'admin.mail.settings.error.invalidFromEmail',
  invalid_from_name: 'admin.mail.settings.error.invalidFromName',
  invalid_domain: 'admin.mail.settings.error.invalidDomain',
}

const ENCRYPTION_OPTIONS: ReadonlyArray<{ value: string; labelKey: MessageKey }> = [
  { value: 'none', labelKey: 'admin.mail.encryption.none' },
  { value: 'starttls', labelKey: 'admin.mail.encryption.starttls' },
  { value: 'tls', labelKey: 'admin.mail.encryption.tls' },
]

function Field(props: {
  field: ConfigField | undefined
  fallbackKey: MessageKey
  label?: string
  children: ReactNode
  htmlFor?: string
}) {
  const t = useT()
  return (
    <FieldRow
      label={props.label ?? t((props.field?.labelKey ?? props.fallbackKey) as MessageKey)}
      hint={props.field?.hintKey ? t(props.field.hintKey as MessageKey) : undefined}
      htmlFor={props.htmlFor}
    >
      {props.children}
    </FieldRow>
  )
}

export function MailSettingsPanel(props: {
  config: AdminConfig
  data: AdminConfigData
  ports: AdminPorts
  onNavigate?: (to: string) => void
}) {
  const t = useT()
  const { config, data, ports } = props
  const fields = config.fields ?? []
  const fieldOf = (key: string) => fields.find((entry) => entry.key === key)

  const [domainsRow, setDomainsRow] = useState<AdminRow | null>(null)
  const [domainsLoading, setDomainsLoading] = useState(true)
  const [draft, setDraft] = useState<MailSettingsDraft>(() => mailDraftFromRecord(data.record, null))
  const [baseline, setBaseline] = useState<MailSettingsDraft>(() => mailDraftFromRecord(data.record, null))
  const [saving, setSaving] = useState(false)
  const [notice, setNotice] = useState<{ tone: NoticeTone; text: string } | null>(null)
  const [confirmRefresh, setConfirmRefresh] = useState(false)
  const actionApi = useAdminAction(ports)

  const loadDomains = useCallback(async () => {
    setDomainsLoading(true)
    const row = await ports.getPolicySetting(MAIL_DOMAINS_POLICY_KEY)
    setDomainsRow(row === null || 'unavailable' in row ? null : row)
    setDomainsLoading(false)
  }, [ports])

  useEffect(() => {
    void loadDomains()
  }, [loadDomains])

  useEffect(() => {
    const next = mailDraftFromRecord(data.record, domainsRow)
    setDraft(next)
    setBaseline(next)
  }, [data.record, domainsRow])

  const changes = mailSettingsChanges(draft, baseline)
  const validation = validateMailSettingsDraft(draft)
  const locked = data.status === 'unavailable' || domainsLoading || saving || actionApi.dialog !== null
  const dirty = changes.any
  useLeaveGuard(dirty)

  const smtp = smtpDraftOf(draft)
  const smtpReady = Boolean(smtp.host && smtp.port >= 1 && smtp.port <= 65535 && smtp.fromEmail)
  const hasPassword = data.record?.hasPassword === true
  const domainCount = domainsToPolicyValue(draft.allowedDomains).split(',').filter(Boolean).length

  const patch = <K extends keyof MailSettingsDraft>(key: K, value: MailSettingsDraft[K]) =>
    setDraft((current) => ({ ...current, [key]: value }))

  const handleReset = () => {
    if (locked) return
    setDraft({ ...baseline })
    setNotice(null)
  }

  const handleRefresh = () => {
    data.reload?.()
    void loadDomains()
    setConfirmRefresh(false)
    setNotice(null)
  }

  const requestRefresh = () => {
    if (!dirty) {
      handleRefresh()
      return
    }
    setConfirmRefresh(true)
  }

  const handleSave = async () => {
    if (locked || !dirty || !validation.ok) return
    setSaving(true)
    setNotice(null)

    let smtpOk = true
    let domainsOk = true
    let failureDetail = ''

    if (changes.smtp) {
      const result = await ports.saveEmailConfig({ ...smtp })
      smtpOk = result.ok
      if (!result.ok) failureDetail = result.message
    }
    if (smtpOk && changes.domains) {
      const result = await ports.savePolicySetting(
        MAIL_DOMAINS_POLICY_KEY,
        { allowedDomains: domainsToPolicyValue(draft.allowedDomains) },
        typeof domainsRow?.revision === 'number' ? domainsRow.revision : undefined,
      )
      domainsOk = result.ok
      if (!result.ok) failureDetail = result.message
    }

    // 两轴都刷新为服务端真实值，避免部分成功时基线错乱。
    data.reload?.()
    if (changes.domains) await loadDomains()
    setSaving(false)
    setDraft({ ...draft })
    setBaseline({ ...draft })

    if (smtpOk && domainsOk) {
      setNotice({ tone: 'info', text: t('admin.mail.settings.notice.saved') })
    } else if (smtpOk && !domainsOk) {
      setNotice({
        tone: 'danger',
        text: `${t('admin.mail.settings.notice.domainsFailed')}${failureDetail ? `: ${failureDetail}` : ''}`,
      })
    } else {
      setNotice({
        tone: 'danger',
        text: `${t('admin.mail.settings.notice.saveFailed')}${failureDetail ? `: ${failureDetail}` : ''}`,
      })
    }
  }

  const statusOfEnabled = (): { text: string; tone: TagTone } => {
    if (dirty && smtp.enabled !== (data.record?.enabled === true)) {
      return smtp.enabled
        ? { text: t('admin.mail.settings.status.pendingEnable'), tone: 'warning' }
        : { text: t('admin.mail.settings.status.pendingDisable'), tone: 'warning' }
    }
    return smtp.enabled
      ? { text: t('admin.mail.settings.status.enabled'), tone: 'success' }
      : { text: t('admin.mail.settings.status.disabled'), tone: 'default' }
  }
  const enabledStatus = statusOfEnabled()
  const smtpStatus = dirty
    ? { text: t('admin.mail.settings.status.pendingSave'), tone: 'warning' as TagTone }
    : smtpReady
      ? { text: t('admin.mail.settings.status.configured'), tone: 'success' as TagTone }
      : { text: t('admin.mail.settings.status.unconfigured'), tone: 'default' as TagTone }
  const domainStatus =
    domainCount > 0
      ? { text: t('admin.mail.settings.status.restricted'), tone: 'info' as TagTone }
      : { text: t('admin.mail.settings.status.unrestricted'), tone: 'default' as TagTone }

  const formattedUpdateAt = formatSettingTime(data.record?.updatedAt)
  const updateText = formattedUpdateAt !== null
    ? t('admin.mail.settings.command.updated', { time: formattedUpdateAt })
    : t('admin.mail.settings.command.updatedFallback')

  const validationError = validation.ok
    ? null
    : validation.code === 'invalid_domain'
      ? t(ERROR_MESSAGE_KEYS[validation.code], { domain: validation.domain ?? '' })
      : t(ERROR_MESSAGE_KEYS[validation.code])

  const saveButton = (
    <Button
      variant="default"
      size="sm"
      disabled={locked || !dirty || !validation.ok}
      onClick={() => void handleSave()}
    >
      {t(smtp.enabled ? 'admin.mail.settings.action.saveAndEnable' : 'admin.mail.settings.action.save')}
    </Button>
  )

  return (
    <div className="flex flex-col gap-4">
      {/* 命令条：状态 + 撤销 / 发送记录 / 测试邮件 / 刷新状态（对齐老仓顶部操作区） */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-line bg-surface p-3">
        <div className="flex min-w-0 items-center gap-2">
          <Tag tone={dirty ? 'warning' : smtp.enabled ? 'success' : 'default'}>
            {dirty
              ? t('admin.mail.settings.command.dirty')
              : t(smtp.enabled ? 'admin.mail.settings.command.enabled' : 'admin.mail.settings.command.disabled')}
          </Tag>
          <p className="truncate text-caption text-muted">
            {dirty ? t('admin.mail.settings.command.dirtyHint') : updateText}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {dirty ? (
            <Button variant="outline" size="sm" disabled={locked} onClick={handleReset}>
              {t('admin.mail.settings.action.undo')}
            </Button>
          ) : null}
          <Button
            variant="outline"
            size="sm"
            disabled={props.onNavigate === undefined}
            onClick={() => props.onNavigate?.('/admin/mail/logs')}
          >
            {t('admin.mail.settings.action.logs')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={locked || dirty || !smtpReady}
            title={
              dirty
                ? t('admin.mail.settings.notice.testDisabledDirty')
                : !smtpReady
                  ? t('admin.mail.settings.notice.testDisabledSmtp')
                  : undefined
            }
            onClick={() =>
              actionApi.triggerAction({
                key: 'test',
                labelKey: 'admin.mail.settings.action.test',
                variant: 'outline',
                intent: 'sendTestEmail',
              })
            }
          >
            {t('admin.mail.settings.action.test')}
          </Button>
          <Button variant="outline" size="sm" disabled={saving} onClick={requestRefresh}>
            {t('admin.mail.settings.action.refresh')}
          </Button>
        </div>
      </div>

      {validationError ? <Notice tone="danger">{validationError}</Notice> : null}
      {notice ? <Notice tone={notice.tone}>{notice.text}</Notice> : null}
      {actionApi.notice ? (
        <Notice tone={actionApi.notice.tone}>
          {t(actionApi.notice.messageKey, actionApi.notice.params)}
          {actionApi.notice.detail ? `: ${actionApi.notice.detail}` : ''}
        </Notice>
      ) : null}

      {/* 1. 账户安全邮件主开关 */}
      <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <h2 className="text-heading font-semibold text-fg">
              {t('admin.mail.settings.section1.title')}
            </h2>
            <p className="mt-1 text-caption leading-[var(--lh-body)] text-muted">
              {t('admin.mail.settings.section1.description')}
            </p>
          </div>
          <Tag tone={enabledStatus.tone}>{enabledStatus.text}</Tag>
        </div>
        <div className="flex items-center justify-between gap-3 rounded-md border border-line bg-raised p-3">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <strong className="text-ui text-fg">{t('admin.mail.settings.section1.policy')}</strong>
              <Tag tone="info">{t('admin.mail.settings.status.savedAfter')}</Tag>
            </div>
            <p className="mt-1 text-caption leading-[var(--lh-body)] text-muted">
              {t('admin.mail.settings.section1.policyBody')}
            </p>
            <p className="mt-1 text-caption leading-[var(--lh-body)] text-muted">
              {t('admin.mail.settings.section1.policyNote')}
            </p>
          </div>
          <Switch
            checked={smtp.enabled}
            disabled={locked}
            aria-label={t('admin.mail.settings.section1.policy')}
            onCheckedChange={(next) => patch('enabled', next)}
          />
        </div>
        {!smtp.enabled ? (
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line-subtle pt-3">
            <p className="text-caption text-muted">{t('admin.mail.settings.section1.footerDisabled')}</p>
            {saveButton}
          </div>
        ) : null}
      </section>

      {/* 2. SMTP 连接与发件身份（启用时展开，对齐老仓条件展示） */}
      {smtp.enabled ? (
        <section className="flex flex-col gap-4 rounded-md border border-line bg-surface p-4">
          <div className="flex items-start justify-between gap-3">
            <div className="min-w-0">
              <h2 className="text-heading font-semibold text-fg">
                {t('admin.mail.settings.section2.title')}
              </h2>
              <p className="mt-1 text-caption leading-[var(--lh-body)] text-muted">
                {t('admin.mail.settings.section2.description')}
              </p>
            </div>
            <Tag tone={smtpStatus.tone}>{smtpStatus.text}</Tag>
          </div>

          <div className="flex flex-col gap-3 rounded-md border border-line bg-raised p-3">
            <h3 className="text-ui font-medium text-fg">{t('admin.mail.settings.group.connection')}</h3>
            <p className="text-caption text-muted">{t('admin.mail.settings.group.connectionDesc')}</p>
            <div className="grid gap-3 sm:grid-cols-3">
              <Field field={fieldOf('host')} fallbackKey="admin.field.smtpHost" htmlFor="admin-mail-host">
                <Input
                  id="admin-mail-host"
                  value={draft.host}
                  disabled={locked}
                  autoComplete="off"
                  placeholder={t((fieldOf('host')?.placeholderKey ?? 'admin.field.smtpHost.placeholder') as MessageKey)}
                  onChange={(event) => patch('host', event.target.value)}
                />
              </Field>
              <Field field={fieldOf('port')} fallbackKey="admin.field.smtpPort" htmlFor="admin-mail-port">
                <InputNumber
                  value={draft.port}
                  min={1}
                  max={65535}
                  disabled={locked}
                  onChange={(next) => patch('port', next)}
                />
              </Field>
              <Field
                field={fieldOf('encryption')}
                fallbackKey="admin.field.mailEncryption"
                htmlFor="admin-mail-encryption"
              >
                <Select
                  value={draft.encryption}
                  options={ENCRYPTION_OPTIONS.map((option) => ({
                    value: option.value,
                    label: t(option.labelKey),
                  }))}
                  disabled={locked}
                  onValueChange={(next) => patch('encryption', next)}
                />
              </Field>
            </div>
          </div>

          <div className="flex flex-col gap-3 rounded-md border border-line bg-raised p-3">
            <h3 className="text-ui font-medium text-fg">{t('admin.mail.settings.group.auth')}</h3>
            <p className="text-caption text-muted">{t('admin.mail.settings.group.authDesc')}</p>
            <div className="grid gap-3 sm:grid-cols-2">
              <Field field={fieldOf('username')} fallbackKey="admin.field.smtpUser" htmlFor="admin-mail-username">
                <Input
                  id="admin-mail-username"
                  value={draft.username}
                  disabled={locked}
                  autoComplete="off"
                  placeholder={t((fieldOf('username')?.placeholderKey ?? 'admin.field.smtpUser.placeholder') as MessageKey)}
                  onChange={(event) => patch('username', event.target.value)}
                />
              </Field>
              <Field
                field={fieldOf('password')}
                fallbackKey="admin.field.smtpPassword"
                label={hasPassword ? t('admin.mail.settings.field.passwordConfigured') : undefined}
                htmlFor="admin-mail-password"
              >
                <Input
                  id="admin-mail-password"
                  type="password"
                  autoComplete="new-password"
                  value={draft.password}
                  disabled={locked}
                  placeholder={t(
                    (hasPassword
                      ? 'admin.mail.settings.field.password.placeholderConfigured'
                      : 'admin.mail.settings.field.password.placeholderEmpty') as MessageKey,
                  )}
                  onChange={(event) => patch('password', event.target.value)}
                />
              </Field>
            </div>
          </div>

          <div className="flex flex-col gap-3 rounded-md border border-line bg-raised p-3">
            <h3 className="text-ui font-medium text-fg">{t('admin.mail.settings.group.sender')}</h3>
            <p className="text-caption text-muted">{t('admin.mail.settings.group.senderDesc')}</p>
            <div className="grid gap-3 sm:grid-cols-2">
              <Field field={fieldOf('fromEmail')} fallbackKey="admin.field.sender" htmlFor="admin-mail-from-email">
                <Input
                  id="admin-mail-from-email"
                  type="email"
                  inputMode="email"
                  autoComplete="off"
                  value={draft.fromEmail}
                  disabled={locked}
                  placeholder={t((fieldOf('fromEmail')?.placeholderKey ?? 'admin.field.sender.placeholder') as MessageKey)}
                  onChange={(event) => patch('fromEmail', event.target.value)}
                />
              </Field>
              <Field field={fieldOf('fromName')} fallbackKey="admin.field.mailFromName" htmlFor="admin-mail-from-name">
                <Input
                  id="admin-mail-from-name"
                  value={draft.fromName}
                  disabled={locked}
                  placeholder={t((fieldOf('fromName')?.placeholderKey ?? 'admin.field.mailFromName.placeholder') as MessageKey)}
                  onChange={(event) => patch('fromName', event.target.value)}
                />
              </Field>
            </div>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line-subtle pt-3">
            <p className="text-caption text-muted">{t('admin.mail.settings.section2.footer')}</p>
            {saveButton}
          </div>
        </section>
      ) : null}

      {/* 3. 电子邮件域名白名单（老仓与 SMTP 同页同保存动作） */}
      <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <h2 className="text-heading font-semibold text-fg">
              {t('admin.mail.settings.section3.title')}
            </h2>
            <p className="mt-1 text-caption leading-[var(--lh-body)] text-muted">
              {t('admin.mail.settings.section3.description')}
            </p>
          </div>
          <Tag tone={domainStatus.tone}>{domainStatus.text}</Tag>
        </div>
        <Field
          field={fieldOf('allowedDomains')}
          fallbackKey="admin.field.allowedDomains"
          htmlFor="admin-mail-allowed-domains"
        >
          <Textarea
            id="admin-mail-allowed-domains"
            value={draft.allowedDomains}
            disabled={locked}
            rows={6}
            spellCheck={false}
            placeholder={t((fieldOf('allowedDomains')?.placeholderKey ?? 'admin.field.allowedDomains.placeholder') as MessageKey)}
            onChange={(event) => patch('allowedDomains', event.target.value)}
          />
        </Field>
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line-subtle pt-3">
          <p className="text-caption text-muted">{t('admin.mail.settings.section3.footer')}</p>
          {saveButton}
        </div>
      </section>

      {confirmRefresh ? (
        <ConfirmDialog
          open
          title={t('admin.mail.settings.refreshConfirm.title')}
          description={t('admin.mail.settings.refreshConfirm.body')}
          confirmLabel={t('admin.mail.settings.action.refresh')}
          cancelLabel={t('admin.common.cancel')}
          onConfirm={handleRefresh}
          onCancel={() => setConfirmRefresh(false)}
        />
      ) : null}

      {actionApi.dialog?.intent === 'sendTestEmail' ? (
        <TestEmailDialog
          recipient={actionApi.dialog.recipient}
          recipientError={actionApi.dialog.recipientError}
          submitting={actionApi.dialog.submitting}
          onRecipientChange={actionApi.setDialogRecipient}
          onConfirm={actionApi.confirmDialog}
          onCancel={actionApi.cancelDialog}
        />
      ) : null}
    </div>
  )
}

/** 后端 RFC3339 更新时间 → 浏览器本地时间；无效或占位时间返回 null 以显示回退文案。 */
function formatSettingTime(value: unknown): string | null {
  if (typeof value !== 'string' || value.length === 0) return null
  const date = new Date(value)
  if (Number.isNaN(date.getTime()) || date.getFullYear() < 2000) return null
  return date.toLocaleString(undefined, { hour12: false })
}
