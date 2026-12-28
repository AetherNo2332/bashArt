import { useState, type ReactNode } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Notice } from '@/shared/ui/notice'
import { useAdminConfigData } from '../../hooks/use-admin-data'
import { WORKSPACES, type WorkspaceMember } from '../../model/configs/workspaces'
import type { AdminPorts } from '../../model/ports'
import { configById } from '../../model/route'
import type { AdminConfig } from '../../model/types'
import { AppearancePane } from '../appearance-pane'
import { AssetsPolicyPane } from '../assets-policy-pane'
import { ConfigForm } from '../config-form'
import { IdentityPolicyPane } from '../identity-policy-pane'
import { PlatformStoragePane } from '../platform-storage-pane'
import { ResponseInterceptionPane } from '../response-interception-pane'
import { StorageQuotaPolicyPane } from '../storage-quota-policy-pane'
import { TaskPolicyPane } from '../task-policy-pane'

/**
 * F 组「系统设置」单入口工作区：左侧按声明分节列出成员，右侧渲染选中项面板。
 *
 * 视图集合 / 顺序 / 分节全部来自 `model/configs/workspaces.ts` 的单一声明，本文件只保留
 * 「kind / id → 组件」的渲染分派，不写第二份视图清单。
 *
 * 采用 master-detail 而非弹窗嵌套：专有面板内部已有自己的对话框（规则预览、草稿自检等），
 * 塞进 Dialog 会形成弹窗叠弹窗。每个面板组件内部固定调用 useAdminConfigData，
 * SettingsCenter 自身不按选中项动态调用 hooks；切换时以 key 重挂，保证草稿与策略状态不跨项串用。
 */

type PaneProps = { configId: string; ports: AdminPorts }

type SettingPane = (props: PaneProps) => ReactNode

/** 通用表单项：取数与渲染都在组件内完成，不在 SettingsCenter 里按选中项调 hook。 */
function FormSettingPane(props: PaneProps) {
  const config = configById(props.configId)!
  const data = useAdminConfigData(config, props.ports)
  return <ConfigForm config={config} data={data} ports={props.ports} />
}

/** 外观项沿用 AppearancePane，不走普通 ConfigForm。 */
function AppearanceSettingPane(props: PaneProps) {
  const config = configById(props.configId)!
  const data = useAdminConfigData(config, props.ports)
  return <AppearancePane config={config} data={data} ports={props.ports} />
}

/** 响应拦截项需把 config + data 透传给专有面板。 */
function ResponseInterceptionSettingPane(props: PaneProps) {
  const config = configById(props.configId)!
  const data = useAdminConfigData(config, props.ports)
  return <ResponseInterceptionPane config={config} data={data} ports={props.ports} />
}

/** kind → 组件：渲染兜底分派，与视图清单无关（视图清单归声明）。 */
const PANE_BY_KIND: Readonly<Record<string, SettingPane>> = {
  form: FormSettingPane,
  'platform-storage': ({ ports }) => <PlatformStoragePane ports={ports} />,
  'storage-quota-policy': ({ ports }) => <StorageQuotaPolicyPane ports={ports} />,
  'task-policy': ({ ports }) => <TaskPolicyPane ports={ports} />,
  'identity-policy': ({ ports }) => <IdentityPolicyPane ports={ports} />,
  'assets-policy': ({ ports }) => <AssetsPolicyPane ports={ports} />,
  'response-interception': ResponseInterceptionSettingPane,
}

/** id → 组件：覆写 kind 兜底；只放确实无法按 kind 区分的项（外观 kind 仍是 form）。 */
const PANE_BY_ID: Readonly<Record<string, SettingPane>> = {
  appearance: AppearanceSettingPane,
}

/** 取 settings 工作区声明；缺失即声明不完整，直接抛错而非静默空列表。 */
function settingsWorkspace() {
  const found = WORKSPACES.find((workspace) => workspace.id === 'settings')
  if (!found) throw new Error('admin: settings workspace declaration missing')
  if (!found.sections) throw new Error('admin: settings workspace declaration has no sections')
  return { members: found.members, sections: found.sections }
}

/** settings 成员全部为 configId 形态；paneKey 形态不属本工作区。 */
function memberConfigId(member: WorkspaceMember): string {
  if ('configId' in member) return member.configId
  throw new Error(`admin: settings workspace does not support paneKey member ${member.paneKey}`)
}

const WS = settingsWorkspace()

/** 左侧分节 → 成员 id 清单；节顺序与节内顺序均沿用声明，不重排。 */
const GROUPS: readonly { titleKey: string; items: readonly string[] }[] = WS.sections.map(
  (section) => ({
    titleKey: section.titleKey,
    items: WS.members
      .filter((member) => member.sectionKey === section.key)
      .map((member) => memberConfigId(member)),
  }),
)

const FIRST_SETTING_ID: string = GROUPS[0]?.items[0] ?? ''
if (FIRST_SETTING_ID === '') throw new Error('admin: settings workspace declaration is empty')

/** 解析面板组件：先查 id 覆写表，再查 kind 兜底表；都缺即声明与分派表不齐，抛错。 */
function paneFor(config: AdminConfig): SettingPane {
  const pane = PANE_BY_ID[config.id] ?? PANE_BY_KIND[config.kind]
  if (!pane) throw new Error(`admin: missing render dispatch for ${config.id} (${config.kind})`)
  return pane
}

export function SettingsCenter(props: {
  ports: AdminPorts
  onReload?: () => void
  onNavigate?: (to: string) => void
}) {
  const t = useT()
  const [selectedId, setSelectedId] = useState<string>(FIRST_SETTING_ID)
  const selectedConfig = configById(selectedId)!
  const SelectedPane = paneFor(selectedConfig)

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
          {GROUPS.map((group) => {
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
                  {t(group.titleKey as MessageKey)}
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
          <SelectedPane key={selectedId} configId={selectedId} ports={props.ports} />
        </div>
      </section>
    </div>
  )
}
