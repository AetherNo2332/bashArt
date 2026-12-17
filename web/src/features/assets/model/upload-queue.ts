/**
 * 批量上传并发调度纯逻辑（4 并发口径，侦察 §2.B / §4.B）。
 * 真实上传走 ingest 端口；这里只算批次与可运行槽位，不碰 File / blob / IO。
 */

export const UPLOAD_CONCURRENCY = 4

export interface QueueBatch {
  batchIndex: number
  keys: string[]
}

/** 按并发上限把队列切成批次：每批最多 `concurrency` 项。 */
export function planBatches(keys: readonly string[], concurrency: number): QueueBatch[] {
  const size = Math.max(1, concurrency)
  const batches: QueueBatch[] = []
  for (let index = 0; index < keys.length; index += size) {
    batches.push({ batchIndex: batches.length, keys: keys.slice(index, index + size) })
  }
  return batches
}

/** 当前可启动的槽位：剩余并发容量内的排队项。 */
export function nextRunning(
  queued: readonly string[],
  runningCount: number,
  concurrency: number,
): string[] {
  const capacity = Math.max(0, concurrency - runningCount)
  return queued.slice(0, capacity)
}
