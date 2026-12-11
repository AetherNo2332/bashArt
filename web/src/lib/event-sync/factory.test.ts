import assert from "node:assert/strict";
import test from "node:test";

import { createEventSync } from "./factory";
import type { Cursor, Envelope, EventLog, Page, ReduceResult, Snapshot, Watermark } from "./contracts";

type Payload = number;

function envelope(seq: number, epoch = "e1"): Envelope<Payload> {
    return {
        eventId: `evt-${seq}`,
        type: "delta",
        scope: { user: "u", domain: "d", id: "s", epoch },
        seq,
        payload: seq,
    };
}

function watermark(overrides: Partial<Watermark> = {}): Watermark {
    return { scopeKey: "k", headSeq: 0, earliestSeq: 1, confirmedSeq: 0, epoch: "e1", gap: false, ...overrides };
}

function assertSeq(cursor: Cursor, seq: number, message?: string): void {
    assert.equal(cursor.seq, seq, message);
}

function page(events: Envelope<Payload>[], nextSeq: number, wm: Watermark, hasMore: boolean, catchUp: Page<Payload>["catchUp"] = "contiguous"): Page<Payload> {
    return { events, nextCursor: { seq: nextSeq }, watermark: wm, hasMore, catchUp };
}

interface HarnessOptions {
    pages: Page<Payload>[];
    head?: Watermark;
    snapshotHead?: number;
    snapshotEpoch?: string;
    baseline?: Payload;
    persist?: (result: ReduceResult<Payload>) => void | Promise<void>;
    schedule?: (callback: () => Promise<void>, delayMs: number) => unknown;
    clear?: (handle: unknown) => void;
    maxPages?: number;
    /** 脚本页用尽后是否重复最后一页；默认重复，便于验证从 confirmed 重放。 */
    repeatLast?: boolean;
    onReset?: (reason: string) => void;
}

function harness(options: HarnessOptions) {
    const reads: Cursor[] = [];
    let index = 0;
    let snapshotCalls = 0;
    const head = options.head ?? watermark({ headSeq: 0, earliestSeq: 1 });
    const snapshots: Snapshot[] = [];
    const log: EventLog<Payload> = {
        async readAfter(cursor) {
            reads.push({ ...cursor });
            const selected = options.repeatLast === false
                ? options.pages[index]
                : options.pages[Math.min(index, options.pages.length - 1)];
            index += 1;
            return selected ?? page([], cursor.seq, head, false);
        },
        async head() {
            return head;
        },
        async snapshot() {
            snapshotCalls += 1;
            const snapshot: Snapshot = {
                key: "k",
                epoch: options.snapshotEpoch ?? "e1",
                headSeq: options.snapshotHead ?? 0,
                payload: null,
            };
            snapshots.push(snapshot);
            return snapshot;
        },
    };
    const resetReasons: string[] = [];
    const sync = createEventSync<Payload>({
        domain: "test-domain",
        subject: "s",
        schemaVersion: "v1",
        log,
        reduce: (baseline, event) => baseline + (event.payload as number),
        snapshotProvider: () => options.baseline ?? 0,
        persist: options.persist,
        schedule: options.schedule,
        clear: options.clear,
        maxPages: options.maxPages,
        batchMs: 5,
        onReset: (reason) => {
            resetReasons.push(reason);
            options.onReset?.(reason);
        },
    });
    return {
        sync,
        reads,
        resetReasons,
        get snapshotCalls() { return snapshotCalls; },
        snapshots,
        head,
        log,
    };
}

test("cursor 续传：按 nextCursor 单调推进，confirmed 在 apply+persist 成功后才前进", async () => {
    const wm = watermark({ headSeq: 3, earliestSeq: 1 });
    const h = harness({
        pages: [
            page([envelope(1), envelope(2)], 2, wm, true),
            page([envelope(3)], 3, wm, false),
        ],
        head: wm,
        persist: (result) => { assert.ok(result.applied > 0); },
    });
    const persisted: number[] = [];
    h.sync.onEvent((event) => persisted.push(event.seq));

    await h.sync.start();

    assert.deepEqual(h.reads.map((cursor) => cursor.seq), [0, 2]);
    assertSeq(h.sync.getConfirmed(), 3);
    assert.equal(h.sync.getState(), 6);
    assert.deepEqual(persisted, [1, 2, 3]);
    const fresh = h.sync.checkFreshness();
    assert.equal(fresh.caughtUp, true);
    assert.equal(fresh.gap, false);
    assert.equal(fresh.resetRequired, false);
    assertSeq(fresh.target, 3);
});

test("resume(cursor) 不回退已有水位，并以注入 cursor 续传", async () => {
    const wm = watermark({ headSeq: 3 });
    const h = harness({
        pages: [page([envelope(3)], 3, wm, false)],
        head: wm,
        repeatLast: false,
    });

    await h.sync.resume({ seq: 2 });
    assert.deepEqual(h.reads.map((cursor) => cursor.seq), [2]);
    assertSeq(h.sync.getConfirmed(), 3);
    assert.equal(h.sync.getState(), 3);

    await h.sync.resume({ seq: 1 });
    assertSeq(h.sync.getConfirmed(), 3);
    assert.equal(h.sync.getState(), 3);
});

test("gap 早退：cursor < earliestSeq-1 时回退 snapshot，绝不应用缺口页事件", async () => {
    const head = watermark({ headSeq: 100, earliestSeq: 1 });
    const gapPage = page([envelope(1)], 1, watermark({ headSeq: 100, earliestSeq: 5 }), false, "missingOrStale");
    const h = harness({ pages: [gapPage], head, snapshotHead: 77, baseline: 999 });

    await h.sync.resume({ seq: 0 });

    assert.equal(h.resetReasons.length, 1);
    assert.match(h.resetReasons[0], /reset-required|gap/);
    assert.equal(h.snapshotCalls, 2); // 冷启动一次 + gap reset 一次
    assert.equal(h.sync.getState(), 999);
    assert.deepEqual(h.sync.getConfirmed(), { seq: 77 });
    assert.deepEqual(h.sync.getTarget(), { seq: 77 });
    const fresh = h.sync.checkFreshness();
    assert.equal(fresh.gap, false);
    assert.equal(fresh.resetRequired, false);
    assert.equal(fresh.caughtUp, true);
});

test("snapshot 回退：重置 state / confirmed / target / epoch 并触发 onReset", async () => {
    const h = harness({ pages: [], snapshotHead: 42, snapshotEpoch: "e7", baseline: 555 });

    await h.sync.fallbackToSnapshot("manual-reset");

    assert.deepEqual(h.resetReasons, ["manual-reset"]);
    assert.equal(h.sync.getState(), 555);
    assert.deepEqual(h.sync.getConfirmed(), { seq: 42 });
    assert.deepEqual(h.sync.getTarget(), { seq: 42 });
    assert.equal(h.sync.getEpoch(), "e7");
});

test("batch 合并：多个页面在单个批量窗口内只 persist 一次", async () => {
    const scheduler: { run: (() => Promise<void>) | null } = { run: null };
    let scheduleCalls = 0;
    let cleared = 0;
    let persistCalls = 0;
    let appliedTotal = 0;
    const notified: number[] = [];
    const wm = watermark({ headSeq: 4 });
    const h = harness({
        pages: [
            page([envelope(1), envelope(2)], 2, wm, true),
            page([envelope(3), envelope(4)], 4, wm, true),
        ],
        head: wm,
    });
    const sync = createEventSync<Payload>({
        domain: "test-domain",
        subject: "s",
        schemaVersion: "v1",
        log: h.log,
        reduce: (baseline, event) => baseline + (event.payload as number),
        snapshotProvider: () => 0,
        persist: (result) => {
            persistCalls += 1;
            appliedTotal += result.applied;
        },
        schedule: (callback) => {
            scheduleCalls += 1;
            scheduler.run = callback;
            return 456;
        },
        clear: () => { cleared += 1; },
        maxPages: 2,
        batchMs: 5,
    });
    sync.onEvent((event) => notified.push(event.seq));

    await sync.start();
    assert.equal(scheduleCalls, 1);
    assert.equal(persistCalls, 0, "未读到流尾时批次仍在窗口内");
    assert.deepEqual(sync.getConfirmed(), { seq: 0 });

    const run = scheduler.run;
    assert.ok(run, "批量窗口回调必须已注入调度器");
    await run();
    assert.equal(persistCalls, 1);
    assert.equal(appliedTotal, 4);
    assert.deepEqual(notified, [1, 2, 3, 4]);
    assert.equal(sync.getState(), 10);
    assertSeq(sync.getConfirmed(), 4);
    assert.ok(cleared >= 1, "flush 后必须清掉批量定时器");
    assert.equal(h.reads.length, 2);
});

test("persist 失败不推进 confirmed，也不改变 state，可从原点重放", async () => {
    const wm = watermark({ headSeq: 2 });
    let attempts = 0;
    const h = harness({
        pages: [page([envelope(1), envelope(2)], 2, wm, false)],
        head: wm,
        persist: () => {
            attempts += 1;
            if (attempts === 1) throw new Error("persist offline");
        },
    });

    await assert.rejects(() => h.sync.start(), /persist offline/);
    assertSeq(h.sync.getConfirmed(), 0);
    assert.equal(h.sync.getState(), 0);

    await h.sync.resume({ seq: 0 });
    assertSeq(h.sync.getConfirmed(), 2);
    assert.equal(h.sync.getState(), 3);
});

test("世代只做等值比较：页世代不等值时触发 reset，不做排序", async () => {
    const head = watermark({ headSeq: 5, epoch: "e1" });
    const mismatch = page([envelope(1)], 1, watermark({ headSeq: 5, epoch: "e2" }), false, "epochMismatch");
    const h = harness({ pages: [mismatch], head, snapshotHead: 9, snapshotEpoch: "e1", baseline: 111 });

    await h.sync.start();

    assert.equal(h.resetReasons.length, 1);
    assert.match(h.resetReasons[0], /epochMismatch/);
    assert.equal(h.sync.getState(), 111);
    assert.equal(h.sync.getEpoch(), "e1");
    assert.deepEqual(h.sync.getConfirmed(), { seq: 9 });
});
