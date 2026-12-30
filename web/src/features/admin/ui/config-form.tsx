import { useEffect, useState, type ReactNode } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import { useLeaveGuard } from '@/shared/hooks/use-leave-guard'
import type { AdminConfigData } from '../hooks/use-admin-data'
import { useAdminAction } from '../hooks/use-admin-action'
import type { AdminPorts } from '../model/ports'
import type { AdminConfig, AdminRow, ConfigField } from '../model/types'
import { validateDraft, type FieldErrorCode } from '../model/validation'
import { FieldRow } from '@/shared/ui/field-row'
import { Notice, type NoticeTone } from '@/shared/ui/notice'
import { TestEmailDialog } from './test-email-dialog'

/**
 * 声明驱动的配置表单：字段 / 控件 / 动作全部从注册表声明派生。
 * 已接通的写动作经端口提交，成功 / 失败展示分类结果；未接通动作按声明禁用，
 * 表单只做本地草稿投影，不造假回执。
 */

function fieldDefault(field: ConfigField): AdminRow[string] {
  if (field.kind === 'switch') return false
  if (field.kind === 'number') return null
  return ''
}

function initDraft(fields: readonly ConfigField[], record: AdminRow | null): AdminRow {
  const draft: AdminRow = {}
  for (const field of fields) {
    draft[field.key] = record?.[field.key] ?? fieldDefault(field)
  }
  return draft
}

/**
 * 草稿是否相对基线发生改动。密码 / 凭证字段（kind: 'password'）不参与 dirty 判定：
 * 凭证留空表示保留既有值，不回显也不应被当成一次真实修改。
 * 导出供装配层做 SPA 路由离开拦截（`useBlocker` / 路由守卫）复用同一判定。
 */
export function hasUnsavedChanges(
  fields: readonly ConfigField[],
  draft: AdminRow,
  baseline: AdminRow,
): boolean {
  for (const field of fields) {
    if (field.kind === 'password') continue
    if (String(draft[field.key] ?? '') !== String(baseline[field.key] ?? '')) return true
  }
  return false
}

function FieldControl(props: {
  field: ConfigField
  value: AdminRow[string]
  disabled: boolean
  onChange: (value: AdminRow[string]) => void
}) {
  const t = useT()
  const { field, value, disabled, onChange } = props

  if (field.kind === 'switch') {
    return (
      <Switch
        checked={value === true}
        disabled={disabled}
        onCheckedChange={(next) => onChange(next)}
      />
    )
  }
  if (field.kind === 'number') {
    return (
      <InputNumber
        value={typeof value === 'number' ? value : null}
        min={field.min}
        max={field.max}
        disabled={disabled}
        onChange={(next) => onChange(next)}
      />
    )
  }
  if (field.kind === 'select') {
    return (
      <Select
        value={typeof value === 'string' ? value : undefined}
        options={(field.options ?? []).map((option) => ({
          value: option.value,
          label: t(option.labelKey as MessageKey),
        }))}
        disabled={disabled}
        placeholder=""
        onValueChange={(next) => onChange(next)}
      />
    )
  }
  if (field.kind === 'textarea' || field.kind === 'json') {
    return (
      <Textarea
        value={typeof value === 'string' ? value : ''}
        disabled={disabled}
        placeholder=""
        rows={field.kind === 'json' ? 4 : 3}
        onChange={(event) => onChange(event.target.value)}
      />
    )
  }
  if (field.kind === 'password') {
    return (
      <Input
        type="password"
        autoComplete="new-password"
        value={typeof value === 'string' ? value : ''}
        disabled={disabled}
        placeholder=""
        onChange={(event) => onChange(event.target.value)}
      />
    )
  }
  return (
    <Input
      value={typeof value === 'string' ? value : ''}
      disabled={disabled}
      placeholder=""
      onChange={(event) => onChange(event.target.value)}
    />
  )
}

type FormNotice = { tone: NoticeTone; text: string } | null

export function ConfigForm(props: {
  config: AdminConfig
  data: AdminConfigData
  ports: AdminPorts
  /** 装配层注入的站内导航；声明式字段提示链接经它跳转（缺省回退原生 href）。 */
  onNavigate?: (to: string) => void
}) {
  const t = useT()
  const fields = props.config.fields ?? []
  const [draft, setDraft] = useState<AdminRow>(() => initDraft(fields, props.data.record))
  const [baseline, setBaseline] = useState<AdminRow>(() => initDraft(fields, props.data.record))
  const [saving, setSaving] = useState(false)
  const [probing, setProbing] = useState(false)
  const [notice, setNotice] = useState<FormNotice>(null)
  const errors = validateDraft(fields, draft)
  const unavailable = props.data.status === 'unavailable'
  const locked = unavailable || saving || probing
  const actionApi = useAdminAction(props.ports)

  const dirty = hasUnsavedChanges(fields, draft, baseline)
  // 有未提交改动时拦截浏览器关闭 / 刷新；SPA 内路由切换守卫归 app 装配层。
  useLeaveGuard(dirty)

  const scope = props.config.policyKey ?? props.config.id
  const record = props.data.record
  // 单键投影取行内 revision；多键投影（access）取每键真实 revision 映射，写轴逐键做 CAS。
  const expectedRevision =
    typeof record?.revision === 'number'
      ? record.revision
      : (record?.revisionByKey as Record<string, number> | undefined)

  // 记录异步到达后，用后端真实值重置草稿与基线；本地未提交修改不入库、不进导出。
  useEffect(() => {
    const next = initDraft(fields, props.data.record)
    setDraft(next)
    setBaseline(next)
  }, [fields, props.data.record])

  const patch = (key: string, value: AdminRow[string]) =>
    setDraft((current) => ({ ...current, [key]: value }))

  const handleReset = () => {
    if (locked) return
    setDraft({ ...baseline })
  }

  const errorText = (code: FieldErrorCode): string => {
    if (code === 'empty') return t('admin.error.empty')
    if (code === 'invalid') return t('admin.error.invalid')
    if (code === 'range') return t('admin.error.range')
    return t('admin.error.json')
  }

  const handleSave = async () => {
    if (locked || Object.keys(errors).length > 0) return
    setSaving(true)
    setNotice(null)
    // allowEmpty 字段留空视为“未声明”：不下发该键，由后端在缺失 / 0 时回落内置默认。
    const draftPayload: AdminRow = { ...draft }
    for (const field of fields) {
      if (field.allowEmpty !== true) continue
      const value = draftPayload[field.key]
      if (value === null || value === undefined || value === '') delete draftPayload[field.key]
    }
    const payload: AdminRow =
      record !== null &&
      typeof record.rawPolicy === 'object' &&
      record.rawPolicy !== null &&
      !Array.isArray(record.rawPolicy)
        ? { ...draftPayload, rawPolicy: record.rawPolicy }
        : draftPayload
    const result =
      props.config.port === 'getEmailConfig'
        ? await props.ports.saveEmailConfig(payload)
        : await props.ports.savePolicySetting(scope, payload, expectedRevision)
    setSaving(false)
    if (result.ok) {
      // 重读后端真实值作为新基线，避免后续保存沿用旧 revision。
      props.data.reload?.()
      setNotice({ tone: 'info', text: t('admin.form.saveSuccess') })
    } else {
      setNotice({ tone: 'danger', text: result.message || t('admin.form.saveFailed') })
    }
  }

  const handleProbe = async () => {
    if (locked) return
    setProbing(true)
    setNotice(null)
    const probe = await props.ports.testStorageConnection()
    setProbing(false)
    if (probe === null) {
      setNotice({ tone: 'danger', text: t('admin.form.probeUnavailable') })
      return
    }
    if (probe.ok) {
      setNotice({
        tone: 'info',
        text: t('admin.form.probeSuccess', { digest: probe.digest, bytes: probe.bytes }),
      })
    } else {
      setNotice({ tone: 'danger', text: probe.message || t('admin.form.probeFailed') })
    }
  }

  const actions: ReactNode = (props.config.actions ?? []).map((action) => {
    const isSave = action.key === 'save'
    const isProbe = action.key === 'probe'
    const disabled =
      (action.disabled ?? unavailable) || saving || probing || (isSave && !dirty)
    const onClick = isSave ? () => void handleSave() : isProbe ? () => void handleProbe() : undefined
    return (
      <Button
        key={action.key}
        variant={action.variant ?? 'outline'}
        size="sm"
        disabled={disabled}
        onClick={
          isSave || isProbe
            ? onClick
            : action.intent !== undefined
              ? () => actionApi.triggerAction(action)
              : undefined
        }
      >
        {t(action.labelKey as MessageKey)}
      </Button>
    )
  })

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-4 sm:grid-cols-2">
        {fields.map((field) => {
          const error = errors[field.key]
          const controlId = `admin-${props.config.id}-${field.key}`
          const hint = field.hintKey ? t(field.hintKey as MessageKey) : undefined
          const hintLink = field.hintLink
          return (
            <FieldRow
              key={field.key}
              label={t(field.labelKey as MessageKey)}
              hint={hintLink ? undefined : hint}
              htmlFor={controlId}
            >
              <FieldControl
                field={field}
                value={draft[field.key] ?? null}
                disabled={locked}
                onChange={(next) => patch(field.key, next)}
              />
              {error ? <p className="text-caption text-danger">{errorText(error)}</p> : null}
              {hintLink ? (
                <p className="text-caption text-muted">
                  {hint ? `${hint} ` : null}
                  <a
                    href={hintLink.to}
                    className="text-info underline underline-offset-2"
                    onClick={(event) => {
                      if (props.onNavigate === undefined) return
                      event.preventDefault()
                      props.onNavigate(hintLink.to)
                    }}
                  >
                    {t(hintLink.labelKey as MessageKey)}
                  </a>
                </p>
              ) : null}
            </FieldRow>
          )
        })}
      </div>
      {notice ? <Notice tone={notice.tone}>{notice.text}</Notice> : null}
      {dirty ? <Notice tone="warning">{t('admin.form.dirtyHint')}</Notice> : null}
      {actionApi.notice ? (
        <Notice tone={actionApi.notice.tone}>
          {t(actionApi.notice.messageKey, actionApi.notice.params)}
          {actionApi.notice.detail ? `: ${actionApi.notice.detail}` : ''}
          {actionApi.notice.details && actionApi.notice.details.length > 0 ? (
            <ul className="mt-1 list-disc space-y-0.5 pl-4">
              {actionApi.notice.details.map((item, index) => (
                <li key={`${index}-${item}`}>{item}</li>
              ))}
            </ul>
          ) : null}
        </Notice>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        {actions}
        {dirty ? (
          <Button variant="outline" size="sm" disabled={locked} onClick={handleReset}>
            {t('admin.form.reset')}
          </Button>
        ) : null}
      </div>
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
