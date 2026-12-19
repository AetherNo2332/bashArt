import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import {
  SECTION_GROUPS,
  isSectionEnabled,
  type SectionGroupId,
  type SettingSectionId,
} from '../model/settings-sections'
import type { AccountFeatureFlags } from '../model/types'

const GROUP_LABELS: Record<SectionGroupId, MessageKey> = {
  general: 'account.group.general',
  creation: 'account.group.creation',
  integrations: 'account.group.integrations',
  support: 'account.group.support',
}

const SECTION_LABELS: Record<SettingSectionId, MessageKey> = {
  profile: 'account.section.profile',
  wallet: 'account.section.wallet',
  preferences: 'account.section.preferences',
  models: 'account.section.models',
  prompts: 'account.section.prompts',
  'agent-memory': 'account.section.agent-memory',
  channels: 'account.section.channels',
  runninghub: 'account.section.runninghub',
  storage: 'account.section.storage',
  'ark-assets': 'account.section.ark-assets',
  feedbacks: 'account.section.feedbacks',
  diagnostics: 'account.section.diagnostics',
}

/**
 * 设置左侧导航：四组分组 + 门控过滤。分组可见性由 flags 派生，
 * 当前分组高亮随深链 section 同步；不做路由跳转之外的业务动作。
 */
export function SettingsNav(props: {
  flags: AccountFeatureFlags
  section: SettingSectionId
  onSelect: (section: SettingSectionId) => void
}) {
  const t = useT()
  const { flags, section, onSelect } = props

  return (
    <nav
      aria-label={t('account.nav.label')}
      className="flex w-52 shrink-0 flex-col gap-5 overflow-y-auto border-r border-line bg-surface px-3 py-4"
    >
      {SECTION_GROUPS.map((group) => {
        const visible = group.sections.filter((item) => isSectionEnabled(item, flags))
        if (visible.length === 0) return null
        return (
          <div key={group.id} role="group" aria-labelledby={`account-group-${group.id}`}>
            <p
              id={`account-group-${group.id}`}
              className="px-2 text-caption text-muted"
            >
              {t(GROUP_LABELS[group.id])}
            </p>
            <div className="mt-1.5 flex flex-col gap-0.5">
              {visible.map((item) => (
                <button
                  key={item}
                  type="button"
                  aria-pressed={item === section}
                  onClick={() => onSelect(item)}
                  className={cn(
                    'flex h-9 items-center rounded-md px-3 text-ui text-muted',
                    'transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
                    'hover:bg-line-subtle hover:text-fg',
                    item === section && 'bg-control-selected-bg text-control-selected-fg',
                  )}
                >
                  {t(SECTION_LABELS[item])}
                </button>
              ))}
            </div>
          </div>
        )
      })}
    </nav>
  )
}
