import { useState } from 'react'
import type { ReactNode } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Segmented } from '@/shared/ui/segmented'
import { useAdminConfigData } from '../../hooks/use-admin-data'
import { configById } from '../../model/route'
import { WORKSPACES, type WorkspaceMember } from '../../model/configs/workspaces'
import type { AdminPorts } from '../../model/ports'
import { ConfigList } from '../config-list'
import { PaymentChannelsPane, PaymentProductsPane, PaymentSettingsPane } from '../panes/payment-channels-pane'

/**
 * 支付 / 额度（C 组）单入口工作区：视图清单、顺序与显示名全部从 `WORKSPACES` 声明派生，
 * 本文件不维护第二份 id 列表或标签表。
 *
 * 顶部视图切换保存在组件本地 state，切换时不引入路由耦合；
 * 本领域不合并写语义，仅在 UI 壳层集成：专有面板原样复用，两个通用列表各自封成子组件
 * 固定调用 useAdminConfigData，避免在工作区内按视图动态调用 hook 违反 hooks 顺序。
 * 所有取数与写操作仍经注入的 AdminPorts，后端能力包、契约与 HTTP 端点零改动。
 */

/** payments 工作区声明（唯一真源 `model/configs/workspaces.ts`）：缺声明直接失败，不退化成空视图列表。 */
const WS = (() => {
  const found = WORKSPACES.find((workspace) => workspace.id === 'payments')
  if (found === undefined) throw new Error('admin: missing payments workspace declaration')
  return found
})()

/** 声明成员 → 视图键：配置成员取 configId，面板成员取 paneKey。 */
function memberKey(member: WorkspaceMember): string {
  return 'configId' in member ? member.configId : member.paneKey
}

/** 按视图键回查承载配置对象；成员未在注册表声明即失败，不静默缺列 / 缺文案。 */
function requireConfig(id: string) {
  const config = configById(id)
  if (config === undefined) throw new Error(`admin: config ${id} is not declared in registry`)
  return config
}

/** 视图选项：顺序即声明顺序，显示名取承载配置的 titleKey（经 i18n 渲染，不建标签表）。 */
const VIEW_OPTIONS: readonly { key: string; titleKey: string }[] = WS.members.map((member) => {
  const key = memberKey(member)
  return { key, titleKey: requireConfig(key).titleKey }
})

/** 默认视图＝声明第一条成员。 */
const DEFAULT_VIEW = (() => {
  const first = WS.members[0]
  if (first === undefined) throw new Error('admin: payments workspace declaration is empty')
  return memberKey(first)
})()

type PaneProps = { ports: AdminPorts; onReload?: () => void }

/** 支付订单列表：固定绑定 payments 配置对象，仅在对应视图挂载时取数。 */
function PaymentOrdersView(props: PaneProps) {
  const config = requireConfig('payments')
  const data = useAdminConfigData(config, props.ports)
  return (
    <ConfigList
      config={config}
      data={data}
      ports={props.ports}
      onReload={props.onReload}
    />
  )
}

/** 支付对账列表：固定绑定 payment-reconciliations 配置对象，仅在对应视图挂载时取数。 */
function PaymentReconciliationsView(props: PaneProps) {
  const config = requireConfig('payment-reconciliations')
  const data = useAdminConfigData(config, props.ports)
  return (
    <ConfigList
      config={config}
      data={data}
      ports={props.ports}
      onReload={props.onReload}
    />
  )
}

/**
 * 渲染分派表：视图键 → 具体组件。payments 声明的全部成员都在表内有覆写，
 * 因此不设按 kind 的兜底分支；出现表外视图键直接失败，而不是渲染错面板。
 */
const PANE_BY_ID: Record<string, (props: PaneProps) => ReactNode> = {
  'payment-channels': (props) => <PaymentChannelsPane ports={props.ports} />,
  'payment-products': (props) => <PaymentProductsPane ports={props.ports} />,
  'payment-settings': (props) => <PaymentSettingsPane ports={props.ports} />,
  payments: (props) => <PaymentOrdersView ports={props.ports} onReload={props.onReload} />,
  'payment-reconciliations': (props) => (
    <PaymentReconciliationsView ports={props.ports} onReload={props.onReload} />
  ),
}

export function PaymentsWorkspace(props: {
  ports: AdminPorts
  onReload?: () => void
  onNavigate?: (to: string) => void
}) {
  const t = useT()
  // 声明类型是 `readonly WorkspaceDecl[]`，成员键被拓宽成 string，故选中态用 string。
  const [view, setView] = useState<string>(DEFAULT_VIEW)

  const Pane = PANE_BY_ID[view]
  if (Pane === undefined) {
    throw new Error(`admin: payments workspace view ${view} has no pane override`)
  }

  return (
    <div className="flex flex-col gap-4">
      <Segmented
        className="self-start"
        aria-label={t('admin.config.payments.title')}
        value={view}
        options={VIEW_OPTIONS.map((option) => ({
          value: option.key,
          label: t(option.titleKey as MessageKey),
        }))}
        onValueChange={setView}
      />

      <Pane ports={props.ports} onReload={props.onReload} />
    </div>
  )
}
