/**
 * 通用存储端口声明（纯类型，无业务语义、不认识 canvasId / 投影 DTO）。
 *
 * key 组合（scope / canvasId / 偏好名）留给 app 装配层；foundation 只提供 raw 字符串读写。
 * 读写失败一律静默降级：同步 get 返回 `null`，同步 set 丢弃；异步 get 返回 `null`，
 * 异步 set 不抛错。失败语义不在端口层分类。
 */

/** 同步 KV 轴：raw key 同步读写，失败静默降级（localStorage 封装）。 */
export interface LocalKvPort {
  /** 读取 raw 字符串；不存在或不可用时返回 `null`。 */
  get(key: string): string | null
  /** 写入 raw 字符串；配额满 / 隐私模式时静默丢弃。 */
  set(key: string, raw: string): void
}

/** 异步 KV 轴：raw key 异步读写（localforage 封装）。 */
export interface AsyncKvPort {
  /** 读取 raw 字符串；不存在或不可用时返回 `null`。 */
  get(key: string): Promise<string | null>
  /** 写入 raw 字符串；失败静默降级。 */
  set(key: string, raw: string): Promise<void>
}
