import type { LogicalSimulationIntent, LogicalSimulationResult } from '../types'

/** 线路匹配模拟轴：只读诊断；失败抛分类化错误，不返回假匹配结果。 */
export interface LogicalSimulationPorts {
  simulateLogicalModel(modelId: string, intent: LogicalSimulationIntent): Promise<LogicalSimulationResult>
}
