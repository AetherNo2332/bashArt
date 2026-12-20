import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Select } from '@/shared/ui/select'
import { Textarea } from '@/shared/ui/textarea'
import { EmptyState } from '@/shared/ui/empty-state'
import { FieldRow } from '@/shared/ui/field-row'
import { Notice } from '@/shared/ui/notice'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

/**
 * 提示词模板：读取 / 切换 / 保存 / 重置。模板合同未对齐前，编辑器与写按钮 disabled，
 * 加载失败走 Notice，无数据走空态。
 */
export function PromptsPane({ data }: PaneProps) {
  const t = useT()
  const [selectedId, setSelectedId] = useState<string | null>(null)

  const selected =
    data.prompts.find((item) => item.id === selectedId) ?? data.prompts[0] ?? null

  const options = data.prompts.map((item) => ({ value: item.id, label: item.name }))

  if (data.prompts.length === 0) {
    return (
      <SettingsCard title={t('account.prompts.title')} description={t('account.prompts.description')}>
        <EmptyState title={t('account.prompts.empty')} description={t('account.prompts.emptyHint')} />
      </SettingsCard>
    )
  }

  return (
    <SettingsCard title={t('account.prompts.title')} description={t('account.prompts.description')}>
      <FieldRow label={t('account.prompts.template')}>
        <Select
          value={selected?.id}
          options={options}
          onValueChange={setSelectedId}
          aria-label={t('account.prompts.template')}
        />
      </FieldRow>
      <FieldRow label={t('account.prompts.content')}>
        <Textarea
          rows={8}
          value={selected?.content ?? ''}
          disabled
          placeholder={t('account.prompts.contentPlaceholder')}
        />
      </FieldRow>
      <div className="flex items-center justify-between gap-2">
        <Notice radius="lg" tone="warning" className="flex-1">
          {t('account.prompts.unavailable')}
        </Notice>
        <div className="flex shrink-0 items-center gap-2">
          <Button variant="outline" size="sm" disabled>
            {t('account.prompts.reset')}
          </Button>
          <Button variant="default" size="sm" disabled>
            {t('account.prompts.save')}
          </Button>
        </div>
      </div>
    </SettingsCard>
  )
}
