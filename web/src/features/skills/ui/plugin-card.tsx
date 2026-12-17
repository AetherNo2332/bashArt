import { Puzzle, Settings, ShieldCheck } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n/index'
import { Button } from '@/shared/ui/button'
import { Switch } from '@/shared/ui/switch'
import { Tag } from '@/shared/ui/tag'
import { cn } from '@/shared/ui/cn'
import type { PluginItem, PluginSource } from '../model/types'

const SOURCE_LABEL_KEY: Record<PluginSource, string> = {
  system: 'skills.plugins.card.source.system',
  official: 'skills.plugins.card.source.official',
  custom: 'skills.plugins.card.source.custom',
}

export interface PluginCardProps {
  plugin: PluginItem
  available: boolean
  onToggle: (plugin: PluginItem) => void
  onSettings: (plugin: PluginItem) => void
}

/** 插件卡：图标 / 名称版本 / 来源可信标记 / 能力标签 / 状态开关 / 设置入口 / 错误横幅。 */
export function PluginCard(props: PluginCardProps) {
  const t = useT()
  const { plugin, available } = props
  const enabled = plugin.status === 'enabled'

  const tags = [plugin.contributionType, plugin.entryPosition, ...plugin.capabilityTags].filter(
    (tag) => tag.trim() !== '',
  )

  return (
    <article className="flex flex-col gap-2 rounded-lg border border-line bg-surface p-3 shadow-xs transition-colors duration-[var(--motion-dur-fast)] hover:border-line-strong">
      <div className="flex items-start gap-2">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-md bg-control-surface text-muted">
          <Puzzle className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-1.5">
            <h3 className="min-w-0 truncate text-ui font-medium text-fg">{plugin.name}</h3>
            <span className="text-caption text-muted">{plugin.version}</span>
          </div>
          <div className="mt-0.5 flex flex-wrap items-center gap-1">
            <Tag>{t(SOURCE_LABEL_KEY[plugin.source] as MessageKey)}</Tag>
            {plugin.trusted ? (
              <Tag tone="success">
                <ShieldCheck className="size-3" />
                {t('skills.plugins.card.trusted')}
              </Tag>
            ) : null}
          </div>
        </div>
        <Button variant="ghost" size="icon-sm" disabled={!available} onClick={() => props.onSettings(plugin)}>
          <Settings />
        </Button>
      </div>

      <p className="line-clamp-2 text-caption leading-[var(--lh-body)] text-muted">{plugin.description}</p>

      {tags.length > 0 ? (
        <div className="flex flex-wrap gap-1">
          {tags.map((tag) => (
            <Tag key={tag} variant="filter">
              {tag}
            </Tag>
          ))}
        </div>
      ) : null}

      {plugin.blockedReason ? (
        <p className="rounded-md bg-danger-soft px-3 py-2 text-caption text-danger">
          {t('skills.plugins.card.errorBanner')}
        </p>
      ) : null}

      <div className="mt-auto flex items-center gap-2 pt-1">
        <span
          className={cn(
            'size-2 rounded-full',
            enabled ? 'bg-success' : 'bg-faint',
          )}
        />
        <span className="text-caption text-muted">
          {enabled ? t('skills.plugins.status.enabled') : t('skills.plugins.status.disabled')}
        </span>
        <div className="ml-auto">
          <Switch
            checked={enabled}
            disabled={!available}
            onCheckedChange={() => props.onToggle(plugin)}
            aria-label={t('skills.plugins.status.enabled')}
          />
        </div>
      </div>
    </article>
  )
}
