import type { StateCreator } from 'zustand'
import type {
  AgentCapabilities,
  AgentContextUsage,
  AgentSessionSummary,
  AgentTraceRow,
  AgentTraceStats,
  ModelOption,
  SkillSummary,
} from './types'

/**
 * 服务端派生投影切片：能力探测、上下文用量、轨迹、模型 / 技能 / 会话目录。
 * 后端缺口未接时保持空态；这里只存投影结果，不做请求编排（请求归 hooks / api）。
 */

export interface DataSlice {
  capabilities: AgentCapabilities
  context: AgentContextUsage
  traceStats: AgentTraceStats
  traceRows: AgentTraceRow[]
  models: ModelOption[]
  skills: SkillSummary[]
  sessions: AgentSessionSummary[]
  dataLoading: boolean
  dataError: string | null
  setCapabilities(value: AgentCapabilities): void
  setContext(value: AgentContextUsage): void
  setTrace(stats: AgentTraceStats, rows: AgentTraceRow[]): void
  setModels(models: ModelOption[]): void
  setSkills(skills: SkillSummary[]): void
  setSessions(sessions: AgentSessionSummary[]): void
  setDataLoading(loading: boolean): void
  setDataError(error: string | null): void
}

const idleCapabilities: AgentCapabilities = {
  available: false,
  permissionModes: [],
  skills: [],
  writeTools: [],
}

const idleContext: AgentContextUsage = {
  measured: false,
  used: 0,
  budget: 0,
  remaining: 0,
  cacheHitRatio: null,
  breakdown: [],
}

export const createDataSlice: StateCreator<DataSlice, [], [], DataSlice> = (set) => ({
  capabilities: idleCapabilities,
  context: idleContext,
  traceStats: { requests: 0, totalUsed: 0, cacheHitRatio: null },
  traceRows: [],
  models: [],
  skills: [],
  sessions: [],
  dataLoading: false,
  dataError: null,

  setCapabilities(value) {
    set({ capabilities: value })
  },

  setContext(value) {
    set({ context: value })
  },

  setTrace(stats, rows) {
    set({ traceStats: stats, traceRows: rows })
  },

  setModels(models) {
    set({ models })
  },

  setSkills(skills) {
    set({ skills: skills })
  },

  setSessions(sessions) {
    set({ sessions })
  },

  setDataLoading(loading) {
    set({ dataLoading: loading })
  },

  setDataError(error) {
    set({ dataError: error })
  },
})
