import type { AdminConfigData } from '../../hooks/use-admin-data'
import type { AdminPorts } from '../../model/ports'
import type { AdminConfig } from '../../model/types'
import { ConfigList } from '../config-list'

/**
 * 请求明细看板：模型生成与下载记录列表。
 * 明细恢复 / 媒体回填依赖 task 合同（B-04），当前为列表外壳占位。
 */
export function LogsPane(props: {
  config: AdminConfig
  data: AdminConfigData
  ports: AdminPorts
  reload: () => void
}) {
  return <ConfigList config={props.config} data={props.data} ports={props.ports} reload={props.reload} />
}
