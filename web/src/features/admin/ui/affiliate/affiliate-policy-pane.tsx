import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { EmptyState } from '@/shared/ui/empty-state'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Tag } from '@/shared/ui/tag'
import type { AdminPorts } from '../../model/ports'
import type {
  BonusPolicyFieldError,
  BonusPolicyFieldKey,
} from '../../model/affiliate-policy-form'
import { useAffiliatePolicy } from '../../hooks/use-affiliate-policy'

/**
 * 注册赠送 / 签到赠送策略管理面（affiliate 能力包）：
 * 策略文档读取、两档赠送额度编辑、CAS 保存与恢复默认。
 * 视图只消费 hook 状态与端口结果，不直接取数 / 拼线格式；策略键由能力包合同自持，本面不硬编码。
 *
 * 文案键登记于共享消息源补丁（见面控交付清单）；缺键时按 i18n 回退规则显示键名。
 */

const MSG = {
  unavailable: 'admin.affiliatePolicy.unavailable' as MessageKey,
  description: 'admin.affiliatePolicy.description' as MessageKey,
  revision: 'admin.affiliatePolicy.revision' as MessageKey,
  section: 'admin.affiliatePolicy.section.bonus' as MessageKey,
  signupBonus: 'admin.affiliatePolicy.signupBonus' as MessageKey,
  checkinBonus: 'admin.affiliatePolicy.checkinBonus' as MessageKey,
  dirtyHint: 'admin.affiliatePolicy.dirtyHint' as MessageKey,
  resetTitle: 'admin.affiliatePolicy.resetTitle' as MessageKey,
  resetBody: 'admin.affiliatePolicy.resetBody' as MessageKey,
  resetConfirm: 'admin.affiliatePolicy.resetConfirm' as MessageKey,
  retry: 'admin.affiliatePolicy.retry' as MessageKey,
} satisfies Record<string, MessageKey>

const ERROR_KEY: Record<BonusPolicyFieldError, MessageKey> = {
  nan: 'admin.affiliatePolicy.error.nan' as MessageKey,
  negative: 'admin.affiliatePolicy.error.negative' as MessageKey,
  too_precise: 'admin.affiliatePolicy.error.tooPrecise' as MessageKey,
  out_of_range: 'admin.affiliatePolicy.error.outOfRange' as MessageKey,
}

export function AffiliatePolicyPane(props: { ports: AdminPorts }) {
  const t = useT()
  const ctrl = useAffiliatePolicy(props.ports)
  const { status, snapshot, form, dirty, errors, saving, notice, confirmingReset } = ctrl

  if (status === 'loading' || status === 'unavailable' || snapshot === null) {
    return (
      <EmptyState
        variant="muted"
        title={t(MSG.unavailable)}
        description={t(MSG.description)}
      />
    )
  }

  const locked = saving
  const fieldError = (key: BonusPolicyFieldKey): string | null => {
    const code = errors[key]
    return code === undefined ? null : t(ERROR_KEY[code]!)
  }
  const errorAria = (
    key: BonusPolicyFieldKey,
    errorId: string,
  ): { 'aria-invalid'?: true; 'aria-describedby'?: string } =>
    fieldError(key) === null ? {} : { 'aria-invalid': true, 'aria-describedby': errorId }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <Tag tone="default">{t(MSG.revision, { revision: snapshot.revision })}</Tag>
      </div>

      <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <p className="text-caption font-semibold text-muted">{t(MSG.section)}</p>
        <div className="grid gap-4 sm:grid-cols-2">
          <FieldRow label={t(MSG.signupBonus)} htmlFor="aff-signup-bonus">
            <Input
              id="aff-signup-bonus"
              inputMode="decimal"
              value={form.signupBonus}
              disabled={locked}
              aria-label={t(MSG.signupBonus)}
              {...errorAria('signupBonus', 'aff-signup-bonus-error')}
              onChange={(event) => ctrl.patchScalar('signupBonus', event.target.value)}
            />
            {fieldError('signupBonus') ? (
              <p id="aff-signup-bonus-error" className="text-caption text-danger">
                {fieldError('signupBonus')}
              </p>
            ) : null}
          </FieldRow>
          <FieldRow label={t(MSG.checkinBonus)} htmlFor="aff-checkin-bonus">
            <Input
              id="aff-checkin-bonus"
              inputMode="decimal"
              value={form.checkinBonus}
              disabled={locked}
              aria-label={t(MSG.checkinBonus)}
              {...errorAria('checkinBonus', 'aff-checkin-bonus-error')}
              onChange={(event) => ctrl.patchScalar('checkinBonus', event.target.value)}
            />
            {fieldError('checkinBonus') ? (
              <p id="aff-checkin-bonus-error" className="text-caption text-danger">
                {fieldError('checkinBonus')}
              </p>
            ) : null}
          </FieldRow>
        </div>
      </div>

      {notice ? (
        <Notice tone={notice.tone}>
          {t(notice.messageKey as MessageKey)}
          {notice.detail ? ': ' + notice.detail : ''}
        </Notice>
      ) : null}

      {dirty ? <Notice tone="warning">{t(MSG.dirtyHint)}</Notice> : null}

      <div className="flex flex-wrap items-center gap-2">
        <Button variant="default" size="sm" disabled={locked || !dirty} onClick={ctrl.save}>
          {saving ? t('admin.common.saving') : t('admin.common.save')}
        </Button>
        <Button variant="ghost" size="sm" disabled={locked} onClick={ctrl.askReset}>
          {t('admin.common.reset')}
        </Button>
        <Button variant="ghost" size="sm" disabled={locked} onClick={ctrl.reload}>
          {t(MSG.retry)}
        </Button>
      </div>

      <ConfirmDialog
        open={confirmingReset}
        title={t(MSG.resetTitle)}
        description={t(MSG.resetBody)}
        confirmLabel={t(MSG.resetConfirm)}
        cancelLabel={t('admin.common.cancel')}
        danger
        onConfirm={ctrl.confirmReset}
        onCancel={ctrl.cancelReset}
      />
    </div>
  )
}
