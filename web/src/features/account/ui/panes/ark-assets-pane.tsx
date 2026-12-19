import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

/**
 * 方舟资产：按 kind 分组列表 + 认证组管理。
 * admin 认证配置面未建（B-06），列表与管理入口 disabled，只渲染外壳。
 */
export function ArkAssetsPane(_props: PaneProps) {
  const t = useT()

  return (
    <div className="flex flex-col gap-4">
      <SettingsCard title={t('account.ark.title')} description={t('account.ark.description')}>
        <EmptyState title={t('account.ark.empty')} description={t('account.ark.emptyHint')} />
      </SettingsCard>
      <SettingsCard title={t('account.ark.authGroup')}>
        <div className="flex items-center justify-between gap-4">
          <p className="text-ui text-muted">{t('account.ark.authGroupHint')}</p>
          <Button variant="outline" size="sm" disabled>
            {t('account.ark.manage')}
          </Button>
        </div>
        <Notice radius="lg" tone="warning">{t('account.ark.unavailable')}</Notice>
      </SettingsCard>
    </div>
  )
}
