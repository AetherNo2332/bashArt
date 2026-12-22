/**
 * feedback 能力包门面：只再导出合同类型、端口轴与适配器工厂，供 `app/` 装配注入。
 */

export * from './contracts'
export * from './ports'
export {
  createFeedbackAdapter,
  type FeedbackAdapter,
  type FeedbackAdapterDeps,
} from './adapter'
