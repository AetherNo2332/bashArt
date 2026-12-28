import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Segmented } from '@/shared/ui/segmented'
import { useAdminConfigData } from '../../hooks/use-admin-data'
import { configById } from '../../model/route'
import type { AdminPorts } from '../../model/ports'
import { ConfigList } from '../config-list'
import { PaymentChannelsPane, PaymentProductsPane, PaymentSettingsPane } from '../panes/payment-channels-pane'

/**
 * 支付 / 额度（C 组）单入口工作区：把支付渠道、充值商品、支付设置、订单与对账收回为五视图。
 *
 * 顶部视图切换保存在组件本地 state，切换时不引入路由耦合；
 * 本领域不合并写语义，仅在 UI 壳层集成：专有面板原样复用，两个通用列表各自封成子组件
 * 固定调用 useAdminConfigData，避免在工作区内按视图动态调用 hook 违反 hooks 顺序。
 * 所有取数与写操作仍经注入的 AdminPorts，后端能力包、契约与 HTTP 端点零改动。
 */

type PaymentsWorkspaceView =
  | 'payment-channels'
  | 'payment-products'
  | 'payment-settings'
  | 'payments'
  | 'payment-reconciliations'

/** 支付订单列表：固定绑定 payments 配置对象，仅在对应视图挂载时取数。 */
function PaymentOrdersView(props: { ports: AdminPorts; onReload?: () => void }) {
  const config = configById('payments')!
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
function PaymentReconciliationsView(props: { ports: AdminPorts; onReload?: () => void }) {
  const config = configById('payment-reconciliations')!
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

export function PaymentsWorkspace(props: {
  ports: AdminPorts
  onReload?: () => void
  onNavigate?: (to: string) => void
}) {
  const t = useT()
  const [view, setView] = useState<PaymentsWorkspaceView>('payment-channels')

  return (
    <div className="flex flex-col gap-4">
      <Segmented<PaymentsWorkspaceView>
        className="self-start"
        aria-label={t('admin.config.payments.title')}
        value={view}
        options={[
          { value: 'payment-channels', label: t('admin.config.payment-channels.title') },
          { value: 'payment-products', label: t('admin.config.payment-products.title') },
          { value: 'payment-settings', label: t('admin.config.payment-settings.title') },
          { value: 'payments', label: t('admin.config.payments.title') },
          { value: 'payment-reconciliations', label: t('admin.config.payment-reconciliations.title') },
        ]}
        onValueChange={setView}
      />

      {view === 'payment-channels' ? (
        <PaymentChannelsPane ports={props.ports} />
      ) : view === 'payment-products' ? (
        <PaymentProductsPane ports={props.ports} />
      ) : view === 'payment-settings' ? (
        <PaymentSettingsPane ports={props.ports} />
      ) : view === 'payments' ? (
        <PaymentOrdersView ports={props.ports} onReload={props.onReload} />
      ) : (
        <PaymentReconciliationsView ports={props.ports} onReload={props.onReload} />
      )}
    </div>
  )
}
