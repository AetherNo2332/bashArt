import type { AgentPorts, AgentTransport } from './ports'

/** 未接入端口标记：区分"注入了真实 transport"与"回退空实现"。 */
const UNAVAILABLE_MARKER = Symbol('agent.unavailable-transport')

/**
 * 未接入端口实现：后端合同（B-02/B-03/B-04/B-05/B-06）到位前的默认回退。
 *
 * 只返回明确的空 / 不可用结果，不造本地假成功提交链路；不碰 fetch / 存储 / 事件源。
 * 面板外壳据此渲染 disabled 占位与缺口文案。
 */

function unavailableTransport(): AgentTransport {
  const transport = {
    async openSession() {
      return {
        sessionId: '',
        messages: [],
        approval: null,
        context: {
          measured: false,
          used: 0,
          budget: 0,
          remaining: 0,
          cacheHitRatio: null,
          breakdown: [],
        },
        capabilities: {
          available: false,
          permissionModes: [],
          skills: [],
          writeTools: [],
        },
        trace: { stats: { requests: 0, totalUsed: 0, cacheHitRatio: null }, rows: [] },
      }
    },
    async sendMessage() {
      return { messageId: '', messages: [], conflicts: [] }
    },
    async *subscribeEvents() {
      // 无事件源：空迭代器，不产生伪事件。
      return
    },
    async decideApproval() {
      // 审批合同未接入：无操作。
    },
    async listModels() {
      return []
    },
    async listSkills() {
      return []
    },
    async listSessions() {
      return []
    },
  }
  ;(transport as unknown as Record<symbol, unknown>)[UNAVAILABLE_MARKER] = true
  return transport
}

/** 判断 transport 是否为未接入回退实现。 */
export function isUnavailableTransport(transport: AgentTransport): boolean {
  return (transport as unknown as Record<symbol, unknown>)[UNAVAILABLE_MARKER] === true
}

/** 缺省端口：账号 scope 为空，transport 为未接入实现。 */
export function createUnavailableAgentPorts(): AgentPorts {
  return {
    transport: unavailableTransport(),
    accountScope: '',
  }
}
