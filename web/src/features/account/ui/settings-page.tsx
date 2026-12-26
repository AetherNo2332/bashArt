import { createUnavailableAccountPorts } from '../api/unavailable'
import { useAccountData, type AccountData } from '../hooks/use-account-data'
import { useSettingsSection } from '../hooks/use-settings-section'
import type { AccountPorts } from '../model/ports'
import type { SettingSectionId } from '../model/settings-sections'
import { AgentMemoryPane } from './panes/agent-memory-pane'
import { ArkAssetsPane } from './panes/ark-assets-pane'
import { ChannelsPane } from './panes/channels-pane'
import { DiagnosticsPane } from './panes/diagnostics-pane'
import { FeedbacksPane } from './panes/feedbacks-pane'
import { ModelsPane } from './panes/models-pane'
import { PreferencesPane } from './panes/preferences-pane'
import { ProfilePane } from './panes/profile-pane'
import { PromptsPane } from './panes/prompts-pane'
import { WalletPane } from './panes/wallet-pane'
import { RunningHubPane } from './panes/runninghub-pane'
import { StoragePane } from './panes/storage-pane'
import type { PaneProps } from './panes/shared'
import { SettingsNav } from './settings-nav'

function ActivePane(props: PaneProps & { section: SettingSectionId }) {
  const { section, ...paneProps } = props
  switch (section) {
    case 'preferences':
      return <PreferencesPane {...paneProps} />
    case 'models':
      return <ModelsPane {...paneProps} />
    case 'prompts':
      return <PromptsPane {...paneProps} />
    case 'agent-memory':
      return <AgentMemoryPane {...paneProps} />
    case 'channels':
      return <ChannelsPane {...paneProps} />
    case 'runninghub':
      return <RunningHubPane {...paneProps} />
    case 'storage':
      return <StoragePane {...paneProps} />
    case 'ark-assets':
      return <ArkAssetsPane {...paneProps} />
    case 'feedbacks':
      return <FeedbacksPane {...paneProps} />
    case 'diagnostics':
      return <DiagnosticsPane {...paneProps} />
    case 'wallet':
      return <WalletPane {...paneProps} />
    case 'profile':
    default:
      return <ProfilePane {...paneProps} />
  }
}

/**
 * 设置页：左导航 + 分组面板编排。数据经端口投影，未接入时回退空态外壳；
 * 页面只做装配，取数 / 校验 / 交互规则分别在 hooks 与 model。
 */
export function SettingsPage({ ports }: { ports?: AccountPorts }) {
  const resolvedPorts = ports ?? createUnavailableAccountPorts()
  const data: AccountData = useAccountData(resolvedPorts)
  const { section, selectSection } = useSettingsSection(data.flags)

  return (
    <div className="flex flex-col gap-6 px-4 py-6 md:flex-row md:items-start md:gap-8">
      <SettingsNav flags={data.flags} section={section} onSelect={selectSection} />
      <div key={section} className="bc-pane-enter min-w-0 flex-1">
        <ActivePane section={section} ports={resolvedPorts} data={data} />
      </div>
    </div>
  )
}
