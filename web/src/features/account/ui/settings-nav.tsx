import {
  Activity,
  Brain,
  Cpu,
  FolderKanban,
  HardDrive,
  MessageSquare,
  Plug,
  SlidersHorizontal,
  Sparkles,
  User,
  Wallet,
  Workflow,
  type LucideIcon,
} from 'lucide-react'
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

const SECTION_ICONS: Record<SettingSectionId, LucideIcon> = {
  profile: User,
  wallet: Wallet,
  preferences: SlidersHorizontal,
  models: Cpu,
  prompts: Sparkles,
  'agent-memory': Brain,
  channels: Plug,
  runninghub: Workflow,
  storage: HardDrive,
  'ark-assets': FolderKanban,
  feedbacks: MessageSquare,
  diagnostics: Activity,
}

/**
 * 设置左侧浮动导航轨：
 * - 去除通高灰底盒子与悬空分割线，直接贴合内容自然高度并随滚动 sticky 固定；
 * - 补齐语义图标与层级字距，窄屏回落为横向滚动分组条避免挤压右侧表单。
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
      className={cn(
        'flex shrink-0 gap-4 overflow-x-auto pb-2',
        'md:sticky md:top-20 md:w-52 md:flex-col md:gap-5 md:self-start md:overflow-x-visible md:pb-0',
      )}
    >
      {SECTION_GROUPS.map((group) => {
        const visible = group.sections.filter((item) => isSectionEnabled(item, flags))
        if (visible.length === 0) return null
        return (
          <div
            key={group.id}
            role="group"
            aria-labelledby={`account-group-${group.id}`}
            className="flex shrink-0 items-center gap-1 md:flex-col md:items-stretch md:gap-0"
          >
            <p
              id={`account-group-${group.id}`}
              className="hidden px-2.5 pb-1.5 text-label font-medium tracking-[var(--ls-caps)] text-faint md:block"
            >
              {t(GROUP_LABELS[group.id])}
            </p>
            <div className="flex items-center gap-1 md:flex-col md:items-stretch md:gap-0.5">
              {visible.map((item) => {
                const Icon = SECTION_ICONS[item]
                const active = item === section
                return (
                  <button
                    key={item}
                    type="button"
                    aria-pressed={active}
                    onClick={() => onSelect(item)}
                    className={cn(
                      'group flex h-8 shrink-0 items-center gap-2.5 whitespace-nowrap rounded-lg px-2.5 text-ui',
                      'transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
                      active
                        ? 'bg-control-selected-bg font-medium text-fg'
                        : 'text-muted hover:bg-line-subtle hover:text-fg',
                    )}
                  >
                    <Icon
                      aria-hidden="true"
                      className={cn(
                        'size-4 shrink-0 stroke-[1.75] transition-colors duration-[var(--motion-dur-fast)]',
                        active ? 'text-fg' : 'text-faint group-hover:text-muted',
                      )}
                    />
                    <span>{t(SECTION_LABELS[item])}</span>
                  </button>
                )
              })}
            </div>
          </div>
        )
      })}
    </nav>
  )
}
