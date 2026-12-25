import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { EmptyState } from '@/shared/ui/empty-state'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Tag } from '@/shared/ui/tag'
import { useAssetsPolicy } from '../hooks/use-assets-policy'
import type { AdminPorts } from '../model/ports'
import { ASSETS_POLICY_FIELDS } from '../model/assets-policy-fields'
import type { AssetsPolicyFieldError } from '../model/assets-policy-form'
import type { AdminAssetsPolicyFieldKey } from '../model/types'

/**
 * 资产运行策略管理面（assets 能力包，assets.policy）：
 * 策略文档读取、对象存储传输 / URL 有效期 / 缓冲 / 错误体与回收站保留天数编辑、
 * CAS 保存与恢复默认。字段清单与区间 / 默认值 / 可空性来自能力包元数据，
 * 视图只消费 hook 状态与端口结果，不直接取数 / 拼线格式。
 */

const FIELD_LABEL: Record<AdminAssetsPolicyFieldKey, MessageKey> = {
  transferTimeoutSeconds: 'admin.assetsPolicy.field.transferTimeoutSeconds',
  accessUrlTtlSeconds: 'admin.assetsPolicy.field.accessUrlTtlSeconds',
  providerAccessUrlTtlSeconds: 'admin.assetsPolicy.field.providerAccessUrlTtlSeconds',
  nonSeekableBufferMb: 'admin.assetsPolicy.field.nonSeekableBufferMb',
  errorBodyKb: 'admin.assetsPolicy.field.errorBodyKb',
  recycleBinRetentionDays: 'admin.assetsPolicy.field.recycleBinRetentionDays',
}

const ERROR_KEY: Record<AssetsPolicyFieldError, MessageKey> = {
  required: 'admin.assetsPolicy.error.required',
  invalid: 'admin.assetsPolicy.error.invalid',
  range: 'admin.assetsPolicy.error.range',
}

export function AssetsPolicyPane(props: { ports: AdminPorts }) {
  const t = useT()
  const ctrl = useAssetsPolicy(props.ports)
  const { status, snapshot, form, dirty, errors, saving, notice } = ctrl

  if (status === 'loading' || status === 'unavailable' || snapshot === null) {
    return (
      <EmptyState
        variant="muted"
        title={t('admin.assetsPolicy.unavailable')}
        description={t('admin.assetsPolicy.description')}
      />
    )
  }

  const locked = saving
  const fieldLabel = (key: AdminAssetsPolicyFieldKey): string => t(FIELD_LABEL[key])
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
        <Tag tone="default">{t('admin.assetsPolicy.revision', { revision: snapshot.revision })}</Tag>
      </div>

      <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <p className="text-caption font-semibold text-muted">{t('admin.assetsPolicy.section.limits')}</p>
        <p className="text-caption text-muted">{t('admin.assetsPolicy.hint.limits')}</p>
        <div className="grid gap-4 sm:grid-cols-2">
          {ASSETS_POLICY_FIELDS.map((field) => {
            const inputId = 'ap-' + field.key
            const errorId = inputId + '-error'
            // 可空叶子留空 = 不下发该字段（后端填默认），占位提示与必填叶子区分开。
            const placeholder = field.nullable
              ? t('admin.assetsPolicy.placeholder.blankDefault', { value: String(field.defaultValue) })
              : t('admin.assetsPolicy.placeholder.default', { value: String(field.defaultValue) })
            return (
              <FieldRow key={field.key} label={fieldLabel(field.key)} htmlFor={inputId}>
                <Input
                  id={inputId}
                  inputMode="numeric"
                  value={form[field.key]}
                  placeholder={placeholder}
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
        <p className="text-caption text-muted">{t('admin.assetsPolicy.hint.recycle')}</p>
      </div>

      {notice ? (
        <Notice tone={notice.tone}>
          {t(notice.messageKey)}
          {notice.detail ? ': ' + notice.detail : ''}
        </Notice>
      ) : null}

      {dirty ? <Notice tone="warning">{t('admin.assetsPolicy.dirtyHint')}</Notice> : null}

      <div className="flex flex-wrap items-center gap-2">
        <Button variant="default" size="sm" disabled={locked || !dirty} onClick={ctrl.save}>
          {saving ? t('admin.assetsPolicy.saving') : t('admin.assetsPolicy.save')}
        </Button>
        <Button variant="ghost" size="sm" disabled={locked} onClick={ctrl.askReset}>
          {t('admin.assetsPolicy.reset')}
        </Button>
        <Button variant="ghost" size="sm" disabled={locked} onClick={ctrl.reload}>
          {t('admin.assetsPolicy.retry')}
        </Button>
      </div>

      <ConfirmDialog
        open={ctrl.confirmingReset}
        title={t('admin.assetsPolicy.resetTitle')}
        description={t('admin.assetsPolicy.resetBody')}
        confirmLabel={t('admin.assetsPolicy.resetConfirm')}
        cancelLabel={t('admin.common.cancel')}
        danger
        onConfirm={ctrl.confirmReset}
        onCancel={ctrl.cancelReset}
      />
    </div>
  )
}
