import { useT } from '@/i18n/react'
import { useAdminConfigData } from '../../hooks/use-admin-data'
import { configById } from '../../model/route'
import type { AdminPorts } from '../../model/ports'
import { ConfigForm } from '../config-form'
import { WorkspaceDialog } from './dialog'

/**
 * 功能开放表单的弹窗承载：继续使用 features 配置对象的字段声明与策略 scope，
 * 让「模型来源」开关可从渠道与模型工作区直接配置，不另立第二份字段清单。
 * 仅在弹窗打开时挂载，避免渠道工作区首屏额外取数。
 */
export function ModelSourceDialog(props: { ports: AdminPorts; onClose: () => void }) {
  const t = useT()
  const config = configById('features')
  const data = useAdminConfigData(config, props.ports)
  if (!config) return null
  return (
    <WorkspaceDialog
      open
      wide
      title={t('admin.config.features.title')}
      description={t('admin.config.features.description')}
      onClose={props.onClose}
    >
      <ConfigForm config={config} data={data} ports={props.ports} />
    </WorkspaceDialog>
  )
}
