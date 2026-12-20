import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { validateChannelDraft, type ChannelDraft, type ChannelDraftErrors } from '../../model/validation'
import { EmptyState } from '@/shared/ui/empty-state'
import { FieldRow } from '@/shared/ui/field-row'
import { Notice } from '@/shared/ui/notice'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

const EMPTY_DRAFT: ChannelDraft = { name: '', endpoint: '', secretKey: '', protocolIds: '' }

/**
 * 自定义渠道：新增 / 拉取模型 / 连接校验 / 批量拉取。
 * 渠道与模型目录依赖 provider/logicalmodel（B-03/B-06），写链路 disabled，表单外壳与校验规则先行。
 */
export function ChannelsPane(_props: PaneProps) {
  const t = useT()
  const [draft, setDraft] = useState<ChannelDraft>(EMPTY_DRAFT)
  const errors = validateChannelDraft(draft)

  const patch = (key: keyof ChannelDraft, value: string) =>
    setDraft((current) => ({ ...current, [key]: value }))

  const errorText = (error: ChannelDraftErrors[keyof ChannelDraftErrors]): string => {
    if (error === 'empty') return t('account.channels.fieldEmpty')
    if (error === 'invalid') return t('account.channels.endpointInvalid')
    return ''
  }

  return (
    <div className="flex flex-col gap-4">
      <SettingsCard title={t('account.channels.title')} description={t('account.channels.description')}>
        <EmptyState title={t('account.channels.empty')} description={t('account.channels.emptyHint')} />

        <div className="grid gap-4 sm:grid-cols-2">
          <FieldRow label={t('account.channels.name')} htmlFor="account-channel-name">
            <Input
              id="account-channel-name"
              value={draft.name}
              onChange={(event) => patch('name', event.target.value)}
              aria-invalid={errors.name !== undefined}
            />
            {errors.name ? <p className="text-caption text-danger">{errorText(errors.name)}</p> : null}
          </FieldRow>
          <FieldRow label={t('account.channels.endpoint')} htmlFor="account-channel-endpoint">
            <Input
              id="account-channel-endpoint"
              value={draft.endpoint}
              onChange={(event) => patch('endpoint', event.target.value)}
              aria-invalid={errors.endpoint !== undefined}
            />
            {errors.endpoint ? <p className="text-caption text-danger">{errorText(errors.endpoint)}</p> : null}
          </FieldRow>
          <FieldRow label={t('account.channels.secretKey')} htmlFor="account-channel-secret">
            <Input
              id="account-channel-secret"
              type="password"
              value={draft.secretKey}
              onChange={(event) => patch('secretKey', event.target.value)}
              aria-invalid={errors.secretKey !== undefined}
            />
            {errors.secretKey ? <p className="text-caption text-danger">{errorText(errors.secretKey)}</p> : null}
          </FieldRow>
          <FieldRow label={t('account.channels.protocolIds')} htmlFor="account-channel-protocol">
            <Input
              id="account-channel-protocol"
              value={draft.protocolIds}
              onChange={(event) => patch('protocolIds', event.target.value)}
              aria-invalid={errors.protocolIds !== undefined}
            />
            {errors.protocolIds ? (
              <p className="text-caption text-danger">{errorText(errors.protocolIds)}</p>
            ) : null}
          </FieldRow>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button variant="default" size="sm" disabled>
            {t('account.channels.add')}
          </Button>
          <Button variant="outline" size="sm" disabled>
            {t('account.channels.pullModels')}
          </Button>
          <Button variant="outline" size="sm" disabled>
            {t('account.channels.validate')}
          </Button>
          <Button variant="ghost" size="sm" disabled>
            {t('account.channels.pullAll')}
          </Button>
        </div>
        <Notice radius="lg" tone="warning">{t('account.channels.unavailable')}</Notice>
      </SettingsCard>
    </div>
  )
}
