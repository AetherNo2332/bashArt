import type { AccountData } from '../../hooks/use-account-data'
import type { AccountPorts } from '../../model/ports'

/** 设置分组面板统一入参：端口 + 已投影数据。 */
export interface PaneProps {
  ports: AccountPorts
  data: AccountData
}
