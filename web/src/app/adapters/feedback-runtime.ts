import { createFeedbackAdapter } from '@/capabilities/feedback'
import { createCapabilityRuntime } from './capability-runtime'

const runtime = createCapabilityRuntime()

/** 装配层单例；admin 处置轴与 account 用户提交 / 本人列表轴共用，仅在路由 lazy 回调内动态 import。 */
export const appFeedbackAdapter = createFeedbackAdapter(runtime)
