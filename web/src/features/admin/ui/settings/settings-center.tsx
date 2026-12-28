import { useState, type ReactNode } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Notice } from '@/shared/ui/notice'
import { useAdminConfigData } from '../../hooks/use-admin-data'
import type { AdminPorts } from '../../model/ports'
import { configById } from '../../model/route'
import { AppearancePane } from '../appearance-pane'
import { AssetsPolicyPane } from '../assets-policy-pane'
import { ConfigForm } from '../config-form'
import { IdentityPolicyPane } from '../identity-policy-pane'
import { PlatformStoragePane } from '../platform-storage-pane'
import { ResponseInterceptionPane } from '../response-interception-pane'
import { StorageQuotaPolicyPane } from '../storage-quota-policy-pane'
import { SystemPerformancePane } from '../system-performance-pane'
import { TaskPolicyPane } from '../task-policy-pane'

/**
 * F 组「系统设置」单入口工作区：左侧按四个子域列出 17 个设置项，右侧渲染选中项面板。
 *
 * 采用 master-detail 而非弹窗嵌套：专有面板内部已有自己的对话框（规则预览、草稿自检等），
 * 塞进 Dialog 会形成弹窗叠弹窗。每个需要取数的条目由固定映射的独立子组件调用
 * useAdminConfigData，SettingsCenter 自身不按选中项动态调用 hooks；切换时以 key 重挂，
 * 保证草稿与策略状态不跨组串用。所有分发沿用 admin-shell 既有形态，policyKey 与真源不变。
 */

type SettingId =
  | 'appearance'
  | 'drawing-engine'
  | 'features'
  | 'access'
  | 'email'
  | 'task-policy'
  | 'identity-policy'
  | 'assets-policy'
  | 'storage-quota'
  | 'response-interception'
  | 'billing-auto-refund'
  | 'referral-settings'
  | 'storage'
  | 'storage-access'
  | 'ark-private-assets'
  | 'agent'
  | 'system-performance'

type SettingPane = (props: { ports: AdminPorts }) => ReactNode

/** 表单项：每个 id 由工厂生成独立组件，取数 hook 只在该组件内调用。 */
function formPane(id: SettingId): SettingPane {
  return function FormSettingPane(props: { ports: AdminPorts }) {
    const config = configById(id)!
    const data = useAdminConfigData(config, props.ports)
    return <ConfigForm config={config} data={data} ports={props.ports} />
  }
}

/** 外观项沿用 AppearancePane，不走普通 ConfigForm。 */
function AppearanceSettingPane(props: { ports: AdminPorts }) {
  const config = configById('appearance')!
  const data = useAdminConfigData(config, props.ports)
  return <AppearancePane config={config} data={data} ports={props.ports} />
}

/** 响应拦截项需把 config + data 透传给专有面板。 */
function ResponseInterceptionSettingPane(props: { ports: AdminPorts }) {
  const config = configById('response-interception')!
  const data = useAdminConfigData(config, props.ports)
  return <ResponseInterceptionPane config={config} data={data} ports={props.ports} />
}

const SETTING_PANES: Readonly<Record<SettingId, SettingPane>> = {
  appearance: AppearanceSettingPane,
  'drawing-engine': formPane('drawing-engine'),
  features: formPane('features'),
  access: formPane('access'),
  email: formPane('email'),
  'task-policy': ({ ports }) => <TaskPolicyPane ports={ports} />,
  'identity-policy': ({ ports }) => <IdentityPolicyPane ports={ports} />,
  'assets-policy': ({ ports }) => <AssetsPolicyPane ports={ports} />,
  'storage-quota': ({ ports }) => <StorageQuotaPolicyPane ports={ports} />,
  'response-interception': ResponseInterceptionSettingPane,
  'billing-auto-refund': formPane('billing-auto-refund'),
  'referral-settings': formPane('referral-settings'),
  storage: ({ ports }) => <PlatformStoragePane ports={ports} />,
  'storage-access': formPane('storage-access'),
  'ark-private-assets': formPane('ark-private-assets'),
  agent: formPane('agent'),
  'system-performance': ({ ports }) => <SystemPerformancePane ports={ports} />,
}

const SETTINGS_GROUPS: readonly {
  titleKey: MessageKey
  items: readonly SettingId[]
}[] = [
  {
    titleKey: 'admin.config.appearance.title',
    items: ['appearance', 'drawing-engine', 'features', 'access', 'email'],
  },
  {
    titleKey: 'admin.taskPolicy.section.scalars',
    items: [
      'task-policy',
      'identity-policy',
      'assets-policy',
      'storage-quota',
      'response-interception',
      'billing-auto-refund',
      'referral-settings',
    ],
  },
  {
    titleKey: 'admin.config.storage.title',
    items: ['storage', 'storage-access', 'ark-private-assets'],
  },
  {
    titleKey: 'admin.group.skills',
    items: ['agent', 'system-performance'],
  },
]

const FIRST_SETTING_ID: SettingId = SETTINGS_GROUPS[0]!.items[0]!

export function SettingsCenter(props: {
  ports: AdminPorts
  onReload?: () => void
  onNavigate?: (to: string) => void
}) {
  const t = useT()
  const [selectedId, setSelectedId] = useState<SettingId>(FIRST_SETTING_ID)
  const selectedConfig = configById(selectedId)!
  const SelectedPane = SETTING_PANES[selectedId]

  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-[minmax(260px,320px)_minmax(0,1fr)]">
      <aside
        aria-label={t('admin.group.settings')}
        className="flex min-h-80 flex-col gap-3 rounded-lg border border-line bg-surface p-3"
      >
        <header className="min-w-0">
          <h2 className="text-heading font-semibold text-fg">{t('admin.group.settings')}</h2>
          <p className="mt-1 text-caption text-muted">{t('admin.group.settings.desc')}</p>
        </header>
        <div className="flex flex-col gap-3 overflow-y-auto">
          {SETTINGS_GROUPS.map((group) => {
            const firstId = group.items[0]!
            const active = group.items.includes(selectedId)
            return (
              <div key={group.titleKey} className="flex flex-col gap-1">
                <button
                  type="button"
                  data-settings-group={group.titleKey}
                  aria-pressed={active}
                  onClick={() => setSelectedId(firstId)}
                  className="rounded-md px-2 py-1 text-left text-caption font-semibold text-muted hover:bg-raised hover:text-fg"
                >
                  {t(group.titleKey)}
                </button>
                <div className="flex flex-col gap-1">
                  {group.items.map((id) => {
                    const config = configById(id)!
                    return (
                      <button
                        key={id}
                        type="button"
                        data-settings-item={id}
                        aria-pressed={selectedId === id}
                        onClick={() => setSelectedId(id)}
                        className="rounded-md border border-line bg-raised px-3 py-2 text-left text-ui text-fg hover:bg-surface"
                      >
                        {t(config.titleKey as MessageKey)}
                      </button>
                    )
                  })}
                </div>
              </div>
            )
          })}
        </div>
      </aside>

      <section aria-label={t('admin.group.settings')} className="min-w-0">
        <div className="flex flex-col gap-4">
          <header className="min-w-0">
            <h2 className="text-title font-semibold text-fg">
              {t(selectedConfig.titleKey as MessageKey)}
            </h2>
            <p className="mt-1 text-ui leading-[var(--lh-body)] text-muted">
              {t(selectedConfig.descriptionKey as MessageKey)}
            </p>
          </header>
          {selectedConfig.gap !== undefined && selectedConfig.gapLabelKey !== undefined ? (
            <Notice tone={selectedConfig.gap === 'capability' ? 'info' : 'warning'}>
              {t(selectedConfig.gapLabelKey as MessageKey)}
            </Notice>
          ) : null}
          <SelectedPane key={selectedId} ports={props.ports} />
        </div>
      </section>
    </div>
  )
}
