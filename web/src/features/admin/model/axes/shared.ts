/**
 * 跨能力轴共享的回执类型：写轴失败用判别联合表达（ok + kind + message），
 * 不用 boolean / null 含糊掩盖失败。各轴文件只声明自己拥有的端口与专属形状。
 */

/**
 * 写操作分类结果：`ok=true` 携带存储后的 key 与存储层返回/回读的 revision；
 * 实体确有版本字段时为真实数字，动作型/无版本实体必须显式返回 `null`，不得伪造 0。
 * `ok=false` 携带机器可读 kind 与后端 message。
 */
export type AdminWriteResult =
  | { ok: true; key: string; revision: number | null }
  | { ok: false; kind: string; message: string }

/**
 * 管理面写动作结果（无 revision 的动作不携带存储键；失败给机器可读 kind 与 message）。
 */
export type AdminActionResult = { ok: true } | { ok: false; kind: string; message: string }
