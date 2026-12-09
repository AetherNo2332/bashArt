/**
 * 跨端 event-bus 契约常量（前端只读一侧）。
 *
 * 这些值对齐 docs/design/eventbus-layered-subpackages-construction-plan-2026-12-08.md §5.3：
 * 服务端负责发心跳，前端只锁 watchdog / 建连超时 / 退避默认值与心跳帧识别格式。
 * 业务侧的显式覆盖不是默认值，不在此处收敛。
 */

/** SSE watchdog：容忍连续丢帧（≥ 3 × 服务端 15s 心跳间隔）。 */
export const EVENT_BUS_SSE_HEARTBEAT_TIMEOUT_MS = 45_000;
/** WS watchdog：与 SSE 分开命名，当前值对齐。 */
export const EVENT_BUS_WS_HEARTBEAT_TIMEOUT_MS = 45_000;
/** 建连超时默认值：与 watchdog 同源。 */
export const EVENT_BUS_CONNECT_TIMEOUT_MS = 45_000;
/** 重连退避基数。 */
export const EVENT_BUS_BACKOFF_BASE_MS = 500;
/** 重连退避上限。 */
export const EVENT_BUS_BACKOFF_MAX_MS = 30_000;
/** 退避抖动比例。 */
export const EVENT_BUS_JITTER = 0.2;
/** Retry-After 上限，超出按致命错误处理。 */
export const EVENT_BUS_RETRY_AFTER_CAP_MS = 300_000;
/** 心跳注释帧格式；不是业务事件，parser 忽略 `:` 注释行。 */
export const EVENT_BUS_HEARTBEAT_FRAME = ": heartbeat";
