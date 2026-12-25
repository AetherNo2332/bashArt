import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { EmptyState } from '@/shared/ui/empty-state'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Tag } from '@/shared/ui/tag'
import { useIdentityPolicy } from '../hooks/use-identity-policy'
import type { AdminPorts } from '../model/ports'
import { IDENTITY_POLICY_FIELDS } from '../model/identity-policy-fields'
import type { IdentityPolicyFieldError } from '../model/identity-policy-form'
import type { AdminIdentityPolicyFieldKey } from '../model/types'

/**
 * 身份运行策略管理面（identity 能力包，identity.policy）：
 * 策略文档读取、注册 / 验证码 / 登录频控编辑、CAS 保存与恢复默认。
 * 字段清单与区间 / 默认值来自能力包元数据，视图只消费 hook 状态与端口结果，
 * 不直接取数 / 拼线格式。
 */

const FIELD_LABEL: Record<AdminIdentityPolicyFieldKey, MessageKey> = {
  registerPerHour: 'admin.identityPolicy.field.registerPerHour',
  emailCodePerHour: 'admin.identityPolicy.field.emailCodePerHour',
  loginIpPerTenMinutes: 'admin.identityPolicy.field.loginIpPerTenMinutes',
  loginAccountPerTenMinutes: 'admin.identityPolicy.field.loginAccountPerTenMinutes',
}

const ERROR_KEY: Record<IdentityPolicyFieldError, MessageKey> = {
  required: 'admin.identityPolicy.error.required',
  invalid: 'admin.identityPolicy.error.invalid',
  range: 'admin.identityPolicy.error.range',
}

export function IdentityPolicyPane(props: { ports: AdminPorts }) {
  const t = useT()
  const ctrl = useIdentityPolicy(props.ports)
  const { status, snapshot, form, dirty, errors, saving, notice } = ctrl

  if (status === 'loading' || status === 'unavailable' || snapshot === null) {
    return (
      <EmptyState
        variant="muted"
        title={t('admin.identityPolicy.unavailable')}
        description={t('admin.identityPolicy.description')}
      />
    )
  }

  const locked = saving
  const fieldLabel = (key: AdminIdentityPolicyFieldKey): string => t(FIELD_LABEL[key])
  const fieldError = (key: string): string | null => {
    const code = errors[key]
    return code === undefined ? null : t(ERROR_KEY[code])
  }
  // 字段错误与输入框建立 aria 关联：错误展示时标 aria-invalid 并指向对应错误文本节点。
  const errorAria = (
    key: string,
    errorId: string,
  ): { 'aria-invalid'?: true; 'aria-describedby'?: string } =>
    fieldError(key) === null ? {} : { 'aria-invalid': true, 'aria-describedby': errorId }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <Tag tone="default">{t('admin.identityPolicy.revision', { revision: snapshot.revision })}</Tag>
      </div>

      <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <p className="text-caption font-semibold text-muted">{t('admin.identityPolicy.section.limits')}</p>
        <p className="text-caption text-muted">{t('admin.identityPolicy.hint.zero')}</p>
        <div className="grid gap-4 sm:grid-cols-2">
          {IDENTITY_POLICY_FIELDS.map((field) => {
            const inputId = 'ip-' + field.key
            const errorId = inputId + '-error'
            return (
              <FieldRow key={field.key} label={fieldLabel(field.key)} htmlFor={inputId}>
                <Input
                  id={inputId}
                  inputMode="numeric"
                  value={form[field.key]}
                  placeholder={t('admin.identityPolicy.placeholder.default', {
                    value: String(field.defaultValue),
                  })}
                  disabled={locked}
                  aria-label={fieldLabel(field.key)}
                  {...errorAria(field.key, errorId)}
                  onChange={(event) => ctrl.patch(field.key, event.target.value)}
                />
                {fieldError(field.key) ? (
                  <p id={errorId} className="text-caption text-danger">
                    {fieldError(field.key)}
                  </p>
                ) : null}
              </FieldRow>
            )
          })}
        </div>
      </div>

      {notice ? (
        <Notice tone={notice.tone}>
          {t(notice.messageKey)}
          {notice.detail ? ': ' + notice.detail : ''}
        </Notice>
      ) : null}

      {dirty ? <Notice tone="warning">{t('admin.identityPolicy.dirtyHint')}</Notice> : null}

      <div className="flex flex-wrap items-center gap-2">
        <Button variant="default" size="sm" disabled={locked || !dirty} onClick={ctrl.save}>
          {saving ? t('admin.identityPolicy.saving') : t('admin.identityPolicy.save')}
        </Button>
        <Button variant="ghost" size="sm" disabled={locked} onClick={ctrl.askReset}>
          {t('admin.identityPolicy.reset')}
        </Button>
        <Button variant="ghost" size="sm" disabled={locked} onClick={ctrl.reload}>
          {t('admin.identityPolicy.retry')}
        </Button>
      </div>

      <ConfirmDialog
        open={ctrl.confirmingReset}
        title={t('admin.identityPolicy.resetTitle')}
        description={t('admin.identityPolicy.resetBody')}
        confirmLabel={t('admin.identityPolicy.resetConfirm')}
        cancelLabel={t('admin.common.cancel')}
        danger
        onConfirm={ctrl.confirmReset}
        onCancel={ctrl.cancelReset}
      />
    </div>
  )
}
