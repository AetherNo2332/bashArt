import { DECLARED_NODE_TYPES } from './generated/node-types'

/**
 * 节点类型词表适配器（唯一真源：后端生成物 `./generated/node-types.ts`，
 * 与 `./generated/node-declarations.json` 由后端声明表同批派生）。
 *
 * 运行时类型 id 列表与已知类型集合全部从生成物派生；本文件不筛键、不改值、
 * 不另写第二份手写清单。新增 / 收敛类型的唯一入口是后端声明表重生成，
 * 前端只做生成物 → 读形状的适配。
 */

export { DECLARED_NODE_TYPES }

/** 已知节点类型运行时集合：未声明 id 不在集合内，解析时回退 `unknown`。 */
export const KNOWN_NODE_TYPE_SET: ReadonlySet<string> = new Set(DECLARED_NODE_TYPES)
