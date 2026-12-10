// W3（E-C）：内容核对与 30s/2s 状态轮询解耦的专项证据。
// 用假时钟 + 注入 hidden/environment/foregroundListen/listen，断言：
// 纯状态 tick 零 runCatchUp；30s 前台兜底仍在；forced/前台/断线路径不变；启动一次与 stop 语义不变。
import { expect, test } from "bun:test";
import { CANVAS_AUTHORITY_PROBE_INTERVAL_MS, startCanvasAuthorityProbePolling } from "../src/services/canvas-event-authority-probe";

class FakeClock {
    now = 0;
    private timers = new Map<number, { at: number; callback: () => void }>();
    private nextId = 1;

    readonly schedule = (callback: () => void, delay: number) => {
        const id = this.nextId++;
        this.timers.set(id, { at: this.now + delay, callback });
        return id;
    };

    readonly clear = (id: number) => {
        this.timers.delete(id);
    };

    async advance(ms: number) {
        const target = this.now + ms;
        for (;;) {
            let nextId: number | undefined;
            let next: { at: number; callback: () => void } | undefined;
            for (const [id, timer] of this.timers) {
                if (timer.at <= target && (!next || timer.at < next.at)) {
                    nextId = id;
                    next = timer;
                }
            }
            if (nextId === undefined || !next) break;
            this.timers.delete(nextId);
            this.now = next.at;
            next.callback();
            await settle();
        }
        this.now = target;
    }
}

async function settle() {
    for (let round = 0; round < 20; round += 1) await Promise.resolve();
}

type BootOptions = {
    interval?: number;
    probeOnStart?: boolean;
    hidden?: boolean;
};

function boot(options: BootOptions = {}) {
    const clock = new FakeClock();
    const state = {
        hidden: options.hidden ?? false,
        statusCalls: 0,
        catchUps: 0,
        errors: [] as unknown[],
        foregroundUnregistered: false,
        listenUnregistered: false,
    };
    let externalWake = () => {};
    let externalProbe = () => {};
    let foreground = () => {};
    const controller = startCanvasAuthorityProbePolling({
        canvasId: "canvas-w3",
        pollStatus: async (signal) => {
            if (!signal.aborted) state.statusCalls += 1;
        },
        runCatchUp: async (canvasId) => {
            state.catchUps += 1;
            if (canvasId !== "canvas-w3") state.errors.push(new Error(`unexpected canvasId: ${canvasId}`));
        },
        interval: () => options.interval ?? 2_000,
        environment: {
            hidden: () => state.hidden,
            online: () => true,
            listen: (wake) => {
                externalWake = wake;
                return () => {
                    state.listenUnregistered = true;
                };
            },
            schedule: clock.schedule,
            clear: clock.clear,
        },
        now: () => clock.now,
        foregroundListen: (requestProbe) => {
            foreground = requestProbe;
            return () => {
                state.foregroundUnregistered = true;
            };
        },
        listen: (wake, requestProbe) => {
            externalWake = wake;
            externalProbe = requestProbe;
            return () => {};
        },
        probeOnStart: options.probeOnStart ?? false,
        onProbeError: (error) => state.errors.push(error),
    });
    return {
        clock,
        controller,
        state,
        visibilityForeground: () => foreground(),
        disconnect: () => {
            externalProbe();
            externalWake();
        },
        externalWake: () => externalWake(),
    };
}

test("W3 纯状态 tick（agentActive 2s、无 forced/事件）不产生 runCatchUp", async () => {
    const h = boot({ probeOnStart: false, interval: 2_000 });
    await settle();
    expect(h.state.statusCalls).toBe(1);
    expect(h.state.catchUps).toBe(0);

    await h.clock.advance(6_000);
    expect(h.state.statusCalls).toBe(4);
    expect(h.state.catchUps).toBe(0);
    expect(h.state.errors).toEqual([]);
    h.controller.stop();
});

test("W3 距上次核对 ≥30s 且前台时，状态 tick 仍产生一次低频兜底 runCatchUp", async () => {
    const h = boot({ probeOnStart: false, interval: 2_000 });
    await settle();

    await h.clock.advance(CANVAS_AUTHORITY_PROBE_INTERVAL_MS - 2_000);
    expect(h.state.catchUps).toBe(0);
    await h.clock.advance(2_000);
    expect(h.state.catchUps).toBe(1);
    await h.clock.advance(2_000);
    expect(h.state.catchUps).toBe(1);
    expect(h.state.errors).toEqual([]);
    h.controller.stop();
});

test("W3 后台隐藏时不做低频兜底，仅强制位可在下一次 tick 触发核对", async () => {
    const h = boot({ probeOnStart: false, interval: 2_000, hidden: true });
    await settle();
    await h.clock.advance(CANVAS_AUTHORITY_PROBE_INTERVAL_MS + 2_000);
    expect(h.state.catchUps).toBe(0);

    h.controller.requestProbe();
    // 后台状态心跳由 startCanvasSyncPolling 压到 15s；forced 位在下一次 tick 被消费。
    await h.clock.advance(15_000);
    expect(h.state.catchUps).toBe(1);
    expect(h.state.errors).toEqual([]);
    h.controller.stop();
});

test("W3 requestProbe / 前台 visibilitychange / 断线重连三条强制路径仍产生 runCatchUp", async () => {
    const byRequest = boot({ probeOnStart: false });
    await settle();
    byRequest.controller.requestProbe();
    await byRequest.clock.advance(2_000);
    expect(byRequest.state.catchUps).toBe(1);
    byRequest.controller.stop();

    const byForeground = boot({ probeOnStart: false });
    await settle();
    byForeground.visibilityForeground();
    await byForeground.clock.advance(2_000);
    expect(byForeground.state.catchUps).toBe(1);
    byForeground.controller.stop();

    const byDisconnect = boot({ probeOnStart: false });
    await settle();
    byDisconnect.disconnect();
    await settle();
    expect(byDisconnect.state.catchUps).toBe(1);
    byDisconnect.controller.stop();
});

test("W3 启动一次核对仍发生；agentActive 状态轮询次数不变；stop 后全部停止", async () => {
    const h = boot({ probeOnStart: true, interval: 2_000 });
    await settle();
    expect(h.state.statusCalls).toBe(1);
    expect(h.state.catchUps).toBe(1);

    await h.clock.advance(4_000);
    expect(h.state.statusCalls).toBe(3);
    expect(h.state.catchUps).toBe(1);

    h.controller.stop();
    const statusAtStop = h.state.statusCalls;
    const catchUpsAtStop = h.state.catchUps;
    await h.clock.advance(CANVAS_AUTHORITY_PROBE_INTERVAL_MS * 2);
    h.controller.requestProbe();
    h.visibilityForeground();
    h.disconnect();
    await h.controller.probeNow();
    await settle();
    expect(h.state.statusCalls).toBe(statusAtStop);
    expect(h.state.catchUps).toBe(catchUpsAtStop);
    expect(h.state.foregroundUnregistered).toBe(true);
    expect(h.state.listenUnregistered).toBe(true);
    expect(h.state.errors).toEqual([]);
});
