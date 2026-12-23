import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { EmptyState } from '@/shared/ui/empty-state'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Tag } from '@/shared/ui/tag'
import { useStorageQuotaPolicy } from '../hooks/use-storage-quota-policy'
import type { AdminPorts } from '../model/ports'
import type { StorageQuotaPolicyFieldError } from '../model/storage-quota-policy-form'

/**
 * 存储配额策略管理面（storagequota 能力包）：
 * 策略文档读取、基础规则 / 计划档位 / 用户覆盖编辑、CAS 保存与恢复默认。
 * 视图只消费 hook 状态与端口结果，不直接取数 / 拼线格式。
 */

const ERROR_KEY: Record<StorageQuotaPolicyFieldError, MessageKey> = {
  required: 'admin.storageQuotaPolicy.error.required',
  invalid: 'admin.storageQuotaPolicy.error.invalid',
  range: 'admin.storageQuotaPolicy.error.range',
  duplicate: 'admin.storageQuotaPolicy.error.duplicate',
  maxBelowBase: 'admin.storageQuotaPolicy.error.maxBelowBase',
  maxUploadExceedsMaxUser: 'admin.storageQuotaPolicy.error.maxUploadExceedsMaxUser',
}

export function StorageQuotaPolicyPane(props: { ports: AdminPorts }) {
  const t = useT()
  const ctrl = useStorageQuotaPolicy(props.ports)
  const { status, snapshot, form, dirty, errors, saving, notice } = ctrl

  if (status === 'loading' || status === 'unavailable' || snapshot === null) {
    return (
      <EmptyState
        variant="muted"
        title={t('admin.storageQuotaPolicy.unavailable')}
        description={t('admin.storageQuotaPolicy.description')}
      />
    )
  }

  const locked = saving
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
        <Tag tone="default">
          {t('admin.storageQuotaPolicy.revision', { revision: snapshot.revision })}
        </Tag>
      </div>

      <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <p className="text-caption font-semibold text-muted">
          {t('admin.storageQuotaPolicy.section.scalars')}
        </p>
        <div className="grid gap-4 sm:grid-cols-2">
          <FieldRow label={t('admin.storageQuotaPolicy.defaultBaseGb')} htmlFor="sqp-default-base">
            <Input
              id="sqp-default-base"
              inputMode="decimal"
              value={form.defaultBaseGb}
              disabled={locked}
              aria-label={t('admin.storageQuotaPolicy.defaultBaseGb')}
              {...errorAria('defaultBaseGb', 'sqp-default-base-error')}
              onChange={(event) => ctrl.patchScalar('defaultBaseGb', event.target.value)}
            />
            {fieldError('defaultBaseGb') ? (
              <p id="sqp-default-base-error" className="text-caption text-danger">
                {fieldError('defaultBaseGb')}
              </p>
            ) : null}
          </FieldRow>
          <FieldRow label={t('admin.storageQuotaPolicy.gracePeriodDays')} htmlFor="sqp-grace-days">
            <Input
              id="sqp-grace-days"
              inputMode="numeric"
              value={form.gracePeriodDays}
              disabled={locked}
              aria-label={t('admin.storageQuotaPolicy.gracePeriodDays')}
              {...errorAria('gracePeriodDays', 'sqp-grace-days-error')}
              onChange={(event) => ctrl.patchScalar('gracePeriodDays', event.target.value)}
            />
            {fieldError('gracePeriodDays') ? (
              <p id="sqp-grace-days-error" className="text-caption text-danger">
                {fieldError('gracePeriodDays')}
              </p>
            ) : null}
          </FieldRow>
          <FieldRow label={t('admin.storageQuotaPolicy.dailyUploadGb')} htmlFor="sqp-daily-upload">
            <Input
              id="sqp-daily-upload"
              inputMode="decimal"
              value={form.dailyUploadGb}
              disabled={locked}
              aria-label={t('admin.storageQuotaPolicy.dailyUploadGb')}
              {...errorAria('dailyUploadGb', 'sqp-daily-upload-error')}
              onChange={(event) => ctrl.patchScalar('dailyUploadGb', event.target.value)}
            />
            {fieldError('dailyUploadGb') ? (
              <p id="sqp-daily-upload-error" className="text-caption text-danger">
                {fieldError('dailyUploadGb')}
              </p>
            ) : null}
          </FieldRow>
          <FieldRow label={t('admin.storageQuotaPolicy.maxUploadGb')} htmlFor="sqp-max-upload">
            <Input
              id="sqp-max-upload"
              inputMode="decimal"
              value={form.maxUploadGb}
              disabled={locked}
              aria-label={t('admin.storageQuotaPolicy.maxUploadGb')}
              {...errorAria('maxUploadGb', 'sqp-max-upload-error')}
              onChange={(event) => ctrl.patchScalar('maxUploadGb', event.target.value)}
            />
            {fieldError('maxUploadGb') ? (
              <p id="sqp-max-upload-error" className="text-caption text-danger">
                {fieldError('maxUploadGb')}
              </p>
            ) : null}
          </FieldRow>
          <FieldRow label={t('admin.storageQuotaPolicy.maxUserGb')} htmlFor="sqp-max-user">
            <Input
              id="sqp-max-user"
              inputMode="decimal"
              value={form.maxUserGb}
              disabled={locked}
              aria-label={t('admin.storageQuotaPolicy.maxUserGb')}
              {...errorAria('maxUserGb', 'sqp-max-user-error')}
              onChange={(event) => ctrl.patchScalar('maxUserGb', event.target.value)}
            />
            {fieldError('maxUserGb') ? (
              <p id="sqp-max-user-error" className="text-caption text-danger">
                {fieldError('maxUserGb')}
              </p>
            ) : null}
          </FieldRow>
        </div>
      </div>

      <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="text-caption font-semibold text-muted">
            {t('admin.storageQuotaPolicy.section.plans')}
          </p>
          <Button variant="outline" size="sm" disabled={locked} onClick={ctrl.addPlan}>
            {t('admin.storageQuotaPolicy.addPlan')}
          </Button>
        </div>
        {form.plans.length === 0 ? (
          <p className="text-caption text-muted">{t('admin.storageQuotaPolicy.plansEmpty')}</p>
        ) : (
          form.plans.map((plan, index) => (
            <div key={index} className="flex flex-wrap items-start gap-2">
              <div className="flex min-w-48 flex-1 flex-col gap-1">
                <span className="text-caption text-muted">
                  {t('admin.storageQuotaPolicy.planCode')}
                </span>
                <Input
                  value={plan.planCode}
                  disabled={locked}
                  aria-label={t('admin.storageQuotaPolicy.planCode')}
                  {...errorAria('plans.' + index + '.planCode', 'sqp-plan-' + index + '-code-error')}
                  onChange={(event) => ctrl.patchPlan(index, 'planCode', event.target.value)}
                />
                {fieldError('plans.' + index + '.planCode') ? (
                  <span id={'sqp-plan-' + index + '-code-error'} className="text-caption text-danger">
                    {fieldError('plans.' + index + '.planCode')}
                  </span>
                ) : null}
              </div>
              <div className="flex w-40 flex-col gap-1">
                <span className="text-caption text-muted">
                  {t('admin.storageQuotaPolicy.planBaseGb')}
                </span>
                <Input
                  value={plan.baseGb}
                  inputMode="decimal"
                  disabled={locked}
                  aria-label={t('admin.storageQuotaPolicy.planBaseGb')}
                  {...errorAria('plans.' + index + '.baseGb', 'sqp-plan-' + index + '-base-error')}
                  onChange={(event) => ctrl.patchPlan(index, 'baseGb', event.target.value)}
                />
                {fieldError('plans.' + index + '.baseGb') ? (
                  <span id={'sqp-plan-' + index + '-base-error'} className="text-caption text-danger">
                    {fieldError('plans.' + index + '.baseGb')}
                  </span>
                ) : null}
              </div>
              <Button
                variant="ghost"
                size="sm"
                disabled={locked}
                onClick={() => ctrl.removePlan(index)}
              >
                {t('admin.storageQuotaPolicy.remove')}
              </Button>
            </div>
          ))
        )}
      </div>

      <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="text-caption font-semibold text-muted">
            {t('admin.storageQuotaPolicy.section.overrides')}
          </p>
          <Button variant="outline" size="sm" disabled={locked} onClick={ctrl.addOverride}>
            {t('admin.storageQuotaPolicy.addOverride')}
          </Button>
        </div>
        {form.overrides.length === 0 ? (
          <p className="text-caption text-muted">
            {t('admin.storageQuotaPolicy.overridesEmpty')}
          </p>
        ) : (
          form.overrides.map((override, index) => (
            <div key={index} className="flex flex-wrap items-start gap-2">
              <div className="flex min-w-48 flex-1 flex-col gap-1">
                <span className="text-caption text-muted">
                  {t('admin.storageQuotaPolicy.overrideUserId')}
                </span>
                <Input
                  value={override.userId}
                  disabled={locked}
                  aria-label={t('admin.storageQuotaPolicy.overrideUserId')}
                  {...errorAria('overrides.' + index + '.userId', 'sqp-override-' + index + '-user-error')}
                  onChange={(event) => ctrl.patchOverride(index, 'userId', event.target.value)}
                />
                {fieldError('overrides.' + index + '.userId') ? (
                  <span id={'sqp-override-' + index + '-user-error'} className="text-caption text-danger">
                    {fieldError('overrides.' + index + '.userId')}
                  </span>
                ) : null}
              </div>
              <div className="flex w-40 flex-col gap-1">
                <span className="text-caption text-muted">
                  {t('admin.storageQuotaPolicy.overrideBaseGb')}
                </span>
                <Input
                  value={override.baseGb}
                  inputMode="decimal"
                  placeholder={t('admin.storageQuotaPolicy.optional')}
                  disabled={locked}
                  aria-label={t('admin.storageQuotaPolicy.overrideBaseGb')}
                  {...errorAria('overrides.' + index + '.baseGb', 'sqp-override-' + index + '-base-error')}
                  onChange={(event) => ctrl.patchOverride(index, 'baseGb', event.target.value)}
                />
                {fieldError('overrides.' + index + '.baseGb') ? (
                  <span id={'sqp-override-' + index + '-base-error'} className="text-caption text-danger">
                    {fieldError('overrides.' + index + '.baseGb')}
                  </span>
                ) : null}
              </div>
              <div className="flex w-40 flex-col gap-1">
                <span className="text-caption text-muted">
                  {t('admin.storageQuotaPolicy.overrideMaxGb')}
                </span>
                <Input
                  value={override.maxGb}
                  inputMode="decimal"
                  placeholder={t('admin.storageQuotaPolicy.optional')}
                  disabled={locked}
                  aria-label={t('admin.storageQuotaPolicy.overrideMaxGb')}
                  {...errorAria('overrides.' + index + '.maxGb', 'sqp-override-' + index + '-max-error')}
                  onChange={(event) => ctrl.patchOverride(index, 'maxGb', event.target.value)}
                />
                {fieldError('overrides.' + index + '.maxGb') ? (
                  <span id={'sqp-override-' + index + '-max-error'} className="text-caption text-danger">
                    {fieldError('overrides.' + index + '.maxGb')}
                  </span>
                ) : null}
              </div>
              <Button
                variant="ghost"
                size="sm"
                disabled={locked}
                onClick={() => ctrl.removeOverride(index)}
              >
                {t('admin.storageQuotaPolicy.remove')}
              </Button>
            </div>
          ))
        )}
      </div>

      {notice ? (
        <Notice tone={notice.tone}>
          {t(notice.messageKey)}
          {notice.detail ? ': ' + notice.detail : ''}
        </Notice>
      ) : null}

      {dirty ? <Notice tone="warning">{t('admin.storageQuotaPolicy.dirtyHint')}</Notice> : null}

      <div className="flex flex-wrap items-center gap-2">
        <Button variant="default" size="sm" disabled={locked || !dirty} onClick={ctrl.save}>
          {saving ? t('admin.storageQuotaPolicy.saving') : t('admin.storageQuotaPolicy.save')}
        </Button>
        <Button variant="ghost" size="sm" disabled={locked} onClick={ctrl.askReset}>
          {t('admin.storageQuotaPolicy.reset')}
        </Button>
        <Button variant="ghost" size="sm" disabled={locked} onClick={ctrl.reload}>
          {t('admin.storageQuotaPolicy.retry')}
        </Button>
      </div>

      <ConfirmDialog
        open={ctrl.confirmingReset}
        title={t('admin.storageQuotaPolicy.resetTitle')}
        description={t('admin.storageQuotaPolicy.resetBody')}
        confirmLabel={t('admin.storageQuotaPolicy.resetConfirm')}
        cancelLabel={t('admin.common.cancel')}
        danger
        onConfirm={ctrl.confirmReset}
        onCancel={ctrl.cancelReset}
      />
    </div>
  )
}
