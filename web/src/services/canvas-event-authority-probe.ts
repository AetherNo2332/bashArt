import { startCanvasSyncPolling } from "@/services/canvas-sync-polling";

/** §8 触发点⑤：前台常设低频权威水位核对周期（D2-10' 首版 30s）。 */
export const CANVAS_AUTHORITY_PROBE_INTERVAL_MS = 30_000;

/** 与 canvas-sync-polling 的浏览器环境同构的注入面（测试用虚拟时钟/可见性/在线状态）。 */
export type CanvasAuthorityProbePollingEnvironment = {
    hidden: () => boolean;
    online: () => boolean;
    listen: (wake: () => void) => () => void;
    schedule: (callback: () => void, delay: number) => ReturnType<typeof setTimeout>;
    clear: (timer: ReturnType<typeof setTimeout>) => void;
};

export type CanvasAuthorityProbeOptions = {
    canvasId: string;
    /** 状态轮询体（status GET/租约回填等）；只保留强制位/30s 前台兜底的内容核对门控在其后。 */
    pollStatus: (signal: AbortSignal) => Promise<void> | void;
    /** 事件消费追赶入口；单飞由本模块与消费管道双重保证。 */
    runCatchUp: (canvasId: string) => Promise<unknown>;
    /** 状态轮询间隔（保持调用方现有节奏：connected/agentActive 分支原样）。 */
    interval: () => number;
    /** 实时订阅适配：wake=立即重跑状态轮询；requestProbe=下一次轮询强制内容核对。 */
    listen?: (wake: () => void, requestProbe: () => void) => () => void;
    probeIntervalMs?: number;
    now?: () => number;
    hidden?: () => boolean;
    environment?: CanvasAuthorityProbePollingEnvironment;
    /** 前台/网络恢复监听；false=测试完全接管（不注册全局监听）。 */
    foregroundListen?: false | ((requestProbe: () => void) => () => void);
    onProbeError?: (error: unknown) => void;
    /** 默认 true：打开画布后立即一次自确认水位追赶（无确认记录=after=0）。 */
    probeOnStart?: boolean;
};

export type CanvasAuthorityProbeController = {
    stop: () => void;
    /** 置强制核对位；调用方负责 wake 轮询（实时 invalidate/断线重连路径）。 */
    requestProbe: () => void;
    /** 立即强制一次核对（测试/显式入口）；与在途追赶单飞共享。 */
    probeNow: () => Promise<void>;
};

function defaultOnProbeError(error: unknown) {
    console.warn("画布权威水位核对失败，等待下次触发", error);
}

function listenBrowserForeground(requestProbe: () => void) {
    if (typeof document === "undefined") return () => {};
    const handleVisibility = () => {
        if (!document.hidden) requestProbe();
    };
    document.addEventListener("visibilitychange", handleVisibility);
    const onlineTarget = typeof window === "undefined" ? null : window;
    const handleOnline = () => requestProbe();
    onlineTarget?.addEventListener("online", handleOnline);
    return () => {
        document.removeEventListener("visibilitychange", handleVisibility);
        onlineTarget?.removeEventListener("online", handleOnline);
    };
}

/**
 * canvas 消费侧调度入口（生产与恢复测试共用）：
 * - startCanvasSyncPolling 适配：状态轮询体由调用方注入，节奏不变；
 * - 内容核对门控：状态 tick 只消费强制位或「前台 + 距上次 ≥30s」低频兜底；事件驱动的 canvas_changed 走 consumer 自身排程；
 * - runCatchUp 单飞：在途期间不叠跑，强制请求合并为一次收尾补跑；
 * - 初始订阅：默认启动即强制一次（基线就绪后的 after=0/自确认水位追赶）。
 * 不持有画布业务状态、不造总线；画布状态仍归 store/consumer。
 */
export function startCanvasAuthorityProbePolling(options: CanvasAuthorityProbeOptions): CanvasAuthorityProbeController {
    const now = options.now ?? (() => Date.now());
    const probeIntervalMs = Math.max(0, options.probeIntervalMs ?? CANVAS_AUTHORITY_PROBE_INTERVAL_MS);
    const hidden = options.hidden ?? options.environment?.hidden ?? (() => typeof document !== "undefined" && document.hidden);
    const onProbeError = options.onProbeError ?? defaultOnProbeError;
    let stopped = false;
    let forced = false;
    let pending = false;
    let active: Promise<void> | null = null;
    let lastProbeAt = now();

    const requestProbe = () => {
        forced = true;
    };

    const beginProbe = (forceNow: boolean): Promise<void> | null => {
        if (stopped) return null;
        if (active) {
            if (forceNow || forced) pending = true;
            return active;
        }
        // 周期门控已上提到状态轮询 tick；这里只保留后台抑制（forced/probeOnStart/probeNow 为强制路径，不受门控）。
        if (!forceNow && !forced && hidden()) return null;
        forced = false;
        lastProbeAt = now();
        active = Promise.resolve()
            .then(() => options.runCatchUp(options.canvasId))
            .then(() => undefined)
            .catch((error) => {
                onProbeError(error);
            })
            .finally(() => {
                active = null;
                if (!stopped && pending) {
                    pending = false;
                    forced = true;
                    beginProbe(false);
                }
            });
        return active;
    };

    const maybeProbeOnTick = () => {
        if (stopped) return;
        // W3 心率解耦：状态 tick 不再无条件核对；仅强制位或低频兜底（前台 + ≥30s）才触发。
        if (forced || (!hidden() && now() - lastProbeAt >= probeIntervalMs)) beginProbe(false);
    };

    // 先注册前台/网络监听，再启动轮询：同一 visibilitychange/online 事件里先置强制位、后由 poll 消费。
    const stopForeground = options.foregroundListen === false ? () => {} : (options.foregroundListen ?? listenBrowserForeground)(requestProbe);
    const stopPolling = startCanvasSyncPolling(
        async (signal) => {
            await options.pollStatus(signal);
            if (stopped || signal.aborted) return;
            // 不 await：内容追赶时长不得拖住状态轮询节奏；纯状态 tick（agentActive 2s）不再触发核对。
            maybeProbeOnTick();
        },
        options.environment,
        {
            interval: options.interval,
            listen: options.listen ? (wake) => options.listen!(wake, requestProbe) : undefined,
        },
    );
    if (options.probeOnStart !== false) beginProbe(true);

    return {
        stop() {
            if (stopped) return;
            stopped = true;
            stopPolling();
            stopForeground();
        },
        requestProbe,
        probeNow() {
            return beginProbe(true) ?? active ?? Promise.resolve();
        },
    };
}
