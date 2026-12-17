import { useMemo } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n/index'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { cn } from '@/shared/ui/cn'
import { createUnavailableSkillsPorts } from '../api/unavailable'
import { usePluginCenter } from '../hooks/use-plugin-center'
import type { SkillsPorts } from '../model/ports'
import { PLUGIN_CATEGORIES } from '../model/types'
import type { PluginSource, PluginStatus } from '../model/types'
import { EmptyState } from './empty-state'
import { PluginCard } from './plugin-card'
import { PluginSettingsModal } from './plugin-settings-modal'

const CATEGORY_LABEL_KEY: Record<string, string> = {
  all: 'skills.plugins.category.all',
  text: 'skills.plugins.category.text',
  image: 'skills.plugins.category.image',
  video: 'skills.plugins.category.video',
  audio: 'skills.plugins.category.audio',
  payment: 'skills.plugins.category.payment',
  app: 'skills.plugins.category.app',
}

export interface PluginsPageProps {
  /** 装配层注入的端口；缺省回退未接入占位，页面仍完整渲染筛选 / 卡片 / 空态 / 设置外壳。 */
  ports?: SkillsPorts
}

/** 插件中心页面：只做编排，目录 / 开关 / 设置经 hooks 与端口，视图不直接摸 IO。 */
export function PluginsPage(props: PluginsPageProps) {
  const t = useT()
  const ports = useMemo(() => props.ports ?? createUnavailableSkillsPorts(), [props.ports])
  const center = usePluginCenter(ports)

  const activeCategory = center.filter.category ?? 'all'
  const statusOptions = [
    { value: 'all', label: t('skills.plugins.status.all') },
    { value: 'enabled', label: t('skills.plugins.status.enabled') },
    { value: 'disabled', label: t('skills.plugins.status.disabled') },
  ]
  const sourceOptions = [
    { value: 'all', label: t('skills.plugins.source.all') },
    { value: 'system', label: t('skills.plugins.card.source.system') },
    { value: 'official', label: t('skills.plugins.card.source.official') },
    { value: 'custom', label: t('skills.plugins.card.source.custom') },
  ]

  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <header className="flex flex-wrap items-center gap-2">
        <div className="min-w-0 flex-1">
          <h1 className="text-title font-semibold text-fg">{t('skills.plugins.title')}</h1>
          <p className="text-body text-muted">{t('skills.plugins.subtitle')}</p>
        </div>
        <Button variant="ghost" size="sm" disabled={!ports.available}>
          {t('skills.plugins.adminLink')}
        </Button>
        <Button variant="outline" size="sm" onClick={center.reload}>
          {t('skills.plugins.refresh')}
        </Button>
      </header>

      <div className="flex min-h-0 flex-1 gap-3">
        <aside className="flex w-56 shrink-0 flex-col gap-1 overflow-y-auto rounded-lg border border-line bg-surface p-2">
          {PLUGIN_CATEGORIES.map((category) => {
            const selected = category === activeCategory
            return (
              <button
                key={category}
                type="button"
                aria-pressed={selected}
                onClick={() => center.patchFilter({ category })}
                className={cn(
                  'flex h-9 items-center gap-2 rounded-md px-3 text-ui text-muted',
                  'transition-colors duration-[var(--motion-dur-fast)] hover:bg-line-subtle hover:text-fg',
                  selected && 'bg-control-selected-bg text-control-selected-fg',
                )}
              >
                <span className="min-w-0 flex-1 truncate text-left">{t(CATEGORY_LABEL_KEY[category] as MessageKey)}</span>
              </button>
            )
          })}
        </aside>

        <section className="flex min-w-0 flex-1 flex-col gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <Input
              className="max-w-72"
              placeholder={t('skills.toolbar.searchPlaceholder')}
              value={center.filter.keyword}
              onChange={(event) => center.patchFilter({ keyword: event.target.value })}
            />
            <Select
              className="w-36"
              options={statusOptions}
              value={center.filter.status}
              onValueChange={(value) => center.patchFilter({ status: value as PluginStatus | 'all' })}
            />
            <Select
              className="w-36"
              options={sourceOptions}
              value={center.filter.source}
              onValueChange={(value) => center.patchFilter({ source: value as PluginSource | 'all' })}
            />
          </div>

          {center.plugins.length === 0 ? (
            <EmptyState title={t('skills.plugins.empty')} description={t('skills.common.unavailable')} />
          ) : (
            <div className="grid grid-cols-1 gap-3 overflow-y-auto sm:grid-cols-2 xl:grid-cols-3">
              {center.plugins.map((plugin) => (
                <PluginCard
                  key={plugin.id}
                  plugin={plugin}
                  available={ports.available}
                  onToggle={center.toggle}
                  onSettings={center.openSettings}
                />
              ))}
            </div>
          )}
        </section>
      </div>

      <PluginSettingsModal
        plugin={center.settingsPlugin}
        values={center.settingsValues}
        saving={center.saving}
        unavailable={!ports.available}
        onPatch={center.patchSetting}
        onSave={center.saveSettings}
        onClose={center.closeSettings}
      />
    </div>
  )
}
