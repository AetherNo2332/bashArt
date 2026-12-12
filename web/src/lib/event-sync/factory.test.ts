import assert from "node:assert/strict";
import test from "node:test";

import { createEventSync, EventSyncBlockedError, EventSyncPageInconsistentError } from "./factory";
import type { CommitInput, CommitOutcome, Cursor, Envelope, EventLog, LocksPort, Page, ReduceOutcome, ReduceResult, ResetRequest, Snapshot, Watermark } from "./contracts";

type Payload = number;

/** 三类事件：delta=已安装、ignored-order=可安全忽略的顺序项、blocked-field=数据承载类未安装。 */
function envelope(seq: number, type = "delta", epoch = "e1"): Envelope<Payload> {
    return {
        eventId: `evt-${seq}`,
        type,
        scope: { user: "u", domain: "d", id: "s", epoch },
        seq,
        payload: seq,
    };
}

function watermark(overrides: Partial<Watermark> = {}): Watermark {
    return { scopeKey: "k", headSeq: 0, revision: 0, earliestSeq: 1, claimedSeq: 0, epoch: "e1", gap: false, ...overrides };
}

function assertSeq(cursor: Cursor, seq: number, message?: string): void {
    assert.equal(cursor.seq, seq, message);
}

function page(events: Envelope<Payload>[], nextSeq: number, wm: Watermark, hasMore: boolean, catchUp: Page<Payload>["catchUp"] = "contiguous"): Page<Payload> {
    return { events, nextCursor: { seq: nextSeq }, watermark: wm, hasMore, catchUp };
}

/** reduce 显式声明效果，不再靠引用相等推断是否安装。 */
function applyEvent(baseline: Payload, event: Envelope<Payload>): ReduceOutcome<Payload> {
    if (event.type === "ignored-order") return { state: baseline, effect: "ignored" };
    if (event.type === "blocked-field") return { state: baseline, effect: "blocked" };
    return { state: baseline + (event.payload as number), effect: "applied" };
}

/** 假锁：记录进入/退出顺序，用于证明 commit 在锁回调内执行。 */
function fakeLocks(events: string[] = []): LocksPort {
    return {
        async request<R>(key: string, callback: () => Promise<R>): Promise<R> {
            events.push(`enter:${key}`);
            try {
                return await callback();
            } finally {
                events.push(`exit:${key}`);
            }
        },
    };
}

interface HarnessOptions {
    pages: Page<Payload>[];
    head?: Watermark;
    snapshotHead?: number;
    snapshotEpoch?: string;
    baseline?: Payload;
    commit?: (input: CommitInput<Payload>) => Promise<CommitOutcome<Payload>>;
    /** null = 无锁能力：commit 不得被调用。缺省注入假锁。 */
    locks?: LocksPort | null;
    lockKey?: string;
    schedule?: (callback: () => Promise<void>, delayMs: number) => unknown;
    clear?: (handle: unknown) => void;
    maxPages?: number;
    /** 脚本页用尽后是否重复最后一页；默认重复，便于验证从 confirmed 重放。 */
    repeatLast?: boolean;
    onReset?: (reason: string) => void;
    /** 逐页提交：页边界即确认点。 */
    commitPerPage?: boolean;
    /** 调度器路径失败回调。 */
    onError?: (error: unknown) => void;
    /** 省略 log.head()：域页响应自带权威水位（canvas 口径），不得为每次触发多发一次 GET。 */
    omitHead?: boolean;
    /** 省略 log.snapshot()：域明确不支持快照（canvas ErrCanvasEventSnapshotUnsupported）。 */
    omitSnapshot?: boolean;
    /** 四态 reset 域接管；返回 true 时断言处理器在 lockKey 锁回调内执行。 */
    onResetRequired?: (request: ResetRequest<Payload>) => void | Promise<void>;
}

function harness(options: HarnessOptions) {
    const reads: Cursor[] = [];
    let index = 0;
    let snapshotCalls = 0;
    const head = options.head ?? watermark({ headSeq: 0, earliestSeq: 1 });
    const snapshots: Snapshot[] = [];
    const commitCalls: CommitInput<Payload>[] = [];
    const lockLog: string[] = [];
    const commitImpl: (input: CommitInput<Payload>) => Promise<CommitOutcome<Payload>> = options.commit ?? (async () => ({ status: "committed" as const }));
    let headCalls = 0;
    const log: EventLog<Payload> = {
        async readAfter(cursor) {
            reads.push({ ...cursor });
            const selected = options.repeatLast === false ? options.pages[index] : options.pages[Math.min(index, options.pages.length - 1)];
            index += 1;
            return selected ?? page([], cursor.seq, head, false);
        },
        ...(options.omitHead
            ? {}
            : {
                  async head() {
                      headCalls += 1;
                      return head;
                  },
              }),
        ...(options.omitSnapshot
            ? {}
            : {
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
              }),
    };
    const resetReasons: string[] = [];
    const resetRequests: ResetRequest<Payload>[] = [];
    const sync = createEventSync<Payload>({
        domain: "test-domain",
        subject: "s",
        schemaVersion: "v1",
        log,
        reduce: applyEvent,
        snapshotProvider: () => options.baseline ?? 0,
        commit: async (input) => {
            commitCalls.push(input);
            return commitImpl(input);
        },
        ...(options.locks === null ? {} : { locks: options.locks ?? fakeLocks(lockLog) }),
        lockKey: options.lockKey,
        schedule: options.schedule,
        clear: options.clear,
        maxPages: options.maxPages,
        commitPerPage: options.commitPerPage,
        batchMs: 5,
        onError: options.onError,
        onReset: (reason) => {
            resetReasons.push(reason);
            options.onReset?.(reason);
        },
        onResetRequired: options.onResetRequired
            ? async (request) => {
                  resetRequests.push(request);
                  lockLog.push("reset-handler");
                  await options.onResetRequired!(request);
              }
            : undefined,
    });
    return {
        sync,
        reads,
        resetReasons,
        get snapshotCalls() {
            return snapshotCalls;
        },
        get headCalls() {
            return headCalls;
        },
        resetRequests,
        snapshots,
        head,
        log,
        commitCalls,
        lockLog,
    };
}

test("cursor 续传：按 nextCursor 单调推进，confirmed 在 apply+commit 成功后才前进", async () => {
    const wm = watermark({ headSeq: 3, earliestSeq: 1 });
    const h = harness({
        pages: [page([envelope(1), envelope(2)], 2, wm, true), page([envelope(3)], 3, wm, false)],
        head: wm,
        commit: async (input) => {
            assert.ok(input.events.length > 0);
            assert.equal(input.state, 6, "commit 收到已应用后的投影");
            assertSeq(input.cursor, 3, "commit 收到本批最后已安装事件位点");
            assert.equal(input.watermark.headSeq, 3, "确认水位取事件行位点");
            assert.equal(input.watermark.revision, 0, "无 revision 时按契约记 0，不自造四要素");
            assert.equal(input.watermark.epoch, "e1");
            return { status: "committed" };
        },
    });
    const notified: number[] = [];
    h.sync.onEvent((event) => notified.push(event.seq));

    await h.sync.start();

    assert.deepEqual(
        h.reads.map((cursor) => cursor.seq),
        [0, 2],
    );
    assert.equal(h.commitCalls.length, 1, "一批只提交一次");
    assertSeq(h.sync.getConfirmed(), 3);
    assert.equal(h.sync.getState(), 6);
    assert.deepEqual(notified, [1, 2, 3]);
    const fresh = h.sync.checkFreshness();
    assert.equal(fresh.caughtUp, true);
    assert.equal(fresh.gap, false);
    assert.equal(fresh.resetRequired, false);
    assert.equal(fresh.degraded, false, "提交成功且落盘后不得标记降级");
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
    assert.deepEqual(
        h.reads.map((cursor) => cursor.seq),
        [2],
    );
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
    assert.equal(h.commitCalls.length, 0, "缺口页不得提交");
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

test("batch 合并：多个页面在单个批量窗口内只 commit 一次", async () => {
    const scheduler: { run: (() => Promise<void>) | null } = { run: null };
    let scheduleCalls = 0;
    let cleared = 0;
    let appliedTotal = 0;
    const notified: number[] = [];
    const wm = watermark({ headSeq: 4 });
    const h = harness({
        pages: [page([envelope(1), envelope(2)], 2, wm, true), page([envelope(3), envelope(4)], 4, wm, true)],
        head: wm,
        maxPages: 2,
        schedule: (callback) => {
            scheduleCalls += 1;
            scheduler.run = callback;
            return 456;
        },
        clear: () => {
            cleared += 1;
        },
        commit: async (input) => {
            appliedTotal += input.events.length;
            return { status: "committed" };
        },
    });
    h.sync.onEvent((event) => notified.push(event.seq));

    await h.sync.start();
    assert.equal(scheduleCalls, 1);
    assert.equal(h.commitCalls.length, 0, "未读到流尾时批次仍在窗口内");
    assert.deepEqual(h.sync.getConfirmed(), { seq: 0 });

    const run = scheduler.run;
    assert.ok(run, "批量窗口回调必须已注入调度器");
    await run();
    assert.equal(h.commitCalls.length, 1);
    assert.equal(appliedTotal, 4);
    assert.deepEqual(notified, [1, 2, 3, 4]);
    assert.equal(h.sync.getState(), 10);
    assertSeq(h.sync.getConfirmed(), 4);
    assert.ok(cleared >= 1, "flush 后必须清掉批量定时器");
    assert.equal(h.reads.length, 2);
});

test("commit 抛错不推进 confirmed，也不改变 state，可从原点重放", async () => {
    const wm = watermark({ headSeq: 2 });
    let attempts = 0;
    const h = harness({
        pages: [page([envelope(1), envelope(2)], 2, wm, false)],
        head: wm,
        commit: async () => {
            attempts += 1;
            if (attempts === 1) throw new Error("commit offline");
            return { status: "committed" };
        },
    });

    await assert.rejects(() => h.sync.start(), /commit offline/);
    assertSeq(h.sync.getConfirmed(), 0);
    assert.equal(h.sync.getState(), 0);
    assert.equal(h.commitCalls.length, 1);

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
    assert.equal(h.commitCalls.length, 0, "reset 路径不得提交");
});

test("blocked：数据承载类未安装时整页丢弃，commit 零调用、confirmed 不推进、失败可观测", async () => {
    const wm = watermark({ headSeq: 2 });
    const h = harness({
        pages: [page([envelope(1), envelope(2, "blocked-field")], 2, wm, false)],
        head: wm,
    });

    await assert.rejects(
        () => h.sync.start(),
        (error: unknown) => {
            assert.ok(error instanceof EventSyncBlockedError, "必须抛出可观测的 blocked 错误，不得静默成功");
            assert.equal(error.name, "EventSyncBlockedError");
            assert.equal(error.scopeKey, "test-domain|s|v1");
            assert.deepEqual(
                error.events.map((event) => event.eventId),
                ["evt-2"],
            );
            return true;
        },
    );

    assert.equal(h.commitCalls.length, 0, "blocked 页不得提交");
    assertSeq(h.sync.getConfirmed(), 0, "blocked 页不得推进 confirmed");
    assert.equal(h.sync.getState(), 0, "blocked 页不得部分安装（前一条 applied 也要丢弃）");
});

test("stale：commit 返回 stale 时 confirmed 不推进、本批丢弃、结束本轮", async () => {
    const wm = watermark({ headSeq: 2 });
    let status: CommitOutcome<Payload>["status"] = "stale";
    const h = harness({
        pages: [page([envelope(1), envelope(2)], 2, wm, false)],
        head: wm,
        commit: async () => ({ status }),
    });

    await h.sync.start();

    assert.equal(h.commitCalls.length, 1);
    assertSeq(h.sync.getConfirmed(), 0, "stale 不得推进 confirmed");
    assert.equal(h.sync.getState(), 0, "stale 时本批投影作废");
    assert.equal(h.sync.checkFreshness().degraded, false);

    status = "committed";
    await h.sync.resume({ seq: 0 });
    assert.equal(h.commitCalls.length, 2);
    assertSeq(h.sync.getConfirmed(), 2, "下次触发自 confirmed 重读后推进");
    assert.equal(h.sync.getState(), 3);
});

test("无 locks 能力：commit 零调用、confirmed 内存推进、degraded=true", async () => {
    const wm = watermark({ headSeq: 3 });
    const h = harness({
        pages: [page([envelope(1), envelope(2)], 2, wm, true), page([envelope(3)], 3, wm, false)],
        head: wm,
        locks: null,
        commit: async () => {
            throw new Error("无锁能力时不得调用 commit");
        },
    });

    await h.sync.start();

    assert.equal(h.commitCalls.length, 0, "无锁能力时必须跳过 commit");
    assertSeq(h.sync.getConfirmed(), 3, "降级为会话内存确认");
    assert.equal(h.sync.getState(), 6);
    const fresh = h.sync.checkFreshness();
    assert.equal(fresh.degraded, true, "仅内存确认必须标记 degraded");
    assert.equal(fresh.caughtUp, true);
});

test("commit 在锁回调内调用，缺省锁键=scopeKey，可显式覆盖", async () => {
    const wm = watermark({ headSeq: 1 });
    const lockLog: string[] = [];
    const h = harness({
        pages: [page([envelope(1)], 1, wm, false)],
        head: wm,
        locks: fakeLocks(lockLog),
        commit: async () => {
            lockLog.push("commit");
            return { status: "committed" };
        },
    });

    await h.sync.start();
    assert.deepEqual(lockLog, ["enter:test-domain|s|v1", "commit", "exit:test-domain|s|v1"]);

    const customLog: string[] = [];
    const h2 = harness({
        pages: [page([envelope(1)], 1, wm, false)],
        head: wm,
        lockKey: "canvas-confirm-baselines",
        locks: fakeLocks(customLog),
        commit: async () => {
            customLog.push("commit");
            return { status: "committed" };
        },
    });

    await h2.sync.start();
    assert.deepEqual(customLog, ["enter:canvas-confirm-baselines", "commit", "exit:canvas-confirm-baselines"]);
});

test("全 ignored 批：applied===0 仍提交并推进到本批末位点（ignored 可安全消费，不是无需确认）", async () => {
    const wm = watermark({ headSeq: 2 });
    const results: ReduceResult<Payload>[] = [];
    const h = harness({
        pages: [page([envelope(1, "ignored-order"), envelope(2, "ignored-order")], 2, wm, false)],
        head: wm,
    });
    h.sync.onEvent((_event, result) => results.push(result));

    await h.sync.start();

    assert.equal(h.commitCalls.length, 1, "非空批必须提交，否则同一页会被永久重读（stall）");
    const input = h.commitCalls[0];
    assert.equal(input.events.length, 2);
    assert.equal(input.watermark.headSeq, 2);
    assertSeq(input.cursor, 2, "确认取本批最后一个已消费事件位点");
    assert.equal(input.state, 0, "ignored 不改变投影");
    assertSeq(h.sync.getConfirmed(), 2, "顺序项类放行后确认照常推进");
    assert.equal(h.sync.getState(), 0);
    assert.equal(results.length, 2);
    assert.equal(results[0].applied, 0);
    assert.equal(results[0].ignored, 2);
});

test("applied 与 ignored 混合：ignored 只计数不阻塞确认推进", async () => {
    const wm = watermark({ headSeq: 3 });
    const results: ReduceResult<Payload>[] = [];
    const h = harness({
        pages: [page([envelope(1), envelope(2, "ignored-order"), envelope(3)], 3, wm, false)],
        head: wm,
    });
    h.sync.onEvent((_event, result) => results.push(result));

    await h.sync.start();

    assert.equal(h.commitCalls.length, 1);
    const input = h.commitCalls[0];
    assert.equal(input.state, 4);
    assertSeq(input.cursor, 3);
    assertSeq(h.sync.getConfirmed(), 3);
    assert.equal(h.sync.getState(), 4);
    assert.equal(results.length, 3);
    assert.equal(results[0].applied, 2);
    assert.equal(results[0].ignored, 1, "ignored 必须计入诊断");
    assert.equal(h.sync.checkFreshness().degraded, false);
});

test("逐页提交：每页各自 commit，页边界即确认点，batchMs 不延迟", async () => {
    const wm = watermark({ headSeq: 4 });
    const scheduler: { run: (() => Promise<void>) | null } = { run: null };
    let scheduleCalls = 0;
    const h = harness({
        commitPerPage: true,
        pages: [page([envelope(1), envelope(2)], 2, wm, true), page([envelope(3), envelope(4)], 4, wm, false)],
        head: wm,
        schedule: (callback) => {
            scheduleCalls += 1;
            scheduler.run = callback;
            return 123;
        },
    });

    await h.sync.start();

    assert.equal(scheduleCalls, 0, "逐页模式不得把页事件放进批量窗口");
    assert.equal(scheduler.run, null);
    assert.equal(h.commitCalls.length, 2, "两页两次提交，不得跨页合并");
    assert.deepEqual(
        h.commitCalls.map((input) => input.cursor.seq),
        [2, 4],
    );
    assert.deepEqual(
        h.commitCalls.map((input) => input.watermark.headSeq),
        [2, 4],
        "确认水位取该页末事件行位点",
    );
    assert.deepEqual(
        h.commitCalls.map((input) => input.events.map((event) => event.seq)),
        [
            [1, 2],
            [3, 4],
        ],
    );
    assertSeq(h.sync.getConfirmed(), 4);
    assert.equal(h.sync.getState(), 10);
});

test("逐页提交：完成页取页顶层四要素（顶层 revision 高于末事件时也不得取事件行值）", async () => {
    const wm = watermark({ headSeq: 3, revision: 1000 });
    const h = harness({
        commitPerPage: true,
        pages: [page([envelope(1), { ...envelope(2), revision: 200 }, { ...envelope(3), revision: 200 }], 3, wm, false)],
        head: wm,
        repeatLast: false,
    });

    await h.sync.start();

    assert.equal(h.commitCalls.length, 1);
    const input = h.commitCalls[0];
    assert.equal(input.watermark.headSeq, 3, "完成页水位取页顶层 headSeq");
    assert.equal(input.watermark.revision, 1000, "完成页水位取页顶层 revision，不取末事件 revision");
    assert.equal(input.watermark.claimedSeq, 3, "claimedSeq 与页顶层位点一致");
    assert.equal(input.watermark.epoch, "e1");
    assert.equal(input.cursor.seq, 3);
    assert.equal(input.cursor.revision, 1000, "cursor 同样取页顶层四要素");
    assert.deepEqual(h.sync.getConfirmed(), { seq: 3, revision: 1000 });
    assert.equal(h.sync.getState(), 6, "完成页事件仍全部安装");
});

test("逐页提交：完成页顶层 seq 落后于末事件时退回末事件四要素（确认水位不倒退）", async () => {
    const wm = watermark({ headSeq: 2, revision: 999 });
    const h = harness({
        commitPerPage: true,
        pages: [page([envelope(1), { ...envelope(2), revision: 500 }, { ...envelope(3), revision: 500 }], 3, wm, false)],
        head: wm,
        repeatLast: false,
    });

    await h.sync.start();

    assert.equal(h.commitCalls.length, 1);
    const input = h.commitCalls[0];
    assert.equal(input.watermark.headSeq, 3, "顶层 headSeq 落后时不得采用，必须退回末事件位点");
    assert.equal(input.watermark.revision, 500, "退回末事件四要素");
    assert.equal(input.cursor.seq, 3);
    assert.equal(h.sync.getConfirmed().seq, 3);
    assert.equal(h.sync.getConfirmed().revision, 500);
    assert.equal(h.sync.getState(), 6);
});

test("逐页提交：某页返回 stale 时立即终止本轮，后续页不再读取", async () => {
    const wm = watermark({ headSeq: 2 });
    const h = harness({
        commitPerPage: true,
        pages: [page([envelope(1)], 1, wm, true), page([envelope(2)], 2, wm, false)],
        head: wm,
        commit: async () => ({ status: "stale" }),
    });

    await h.sync.start();

    assert.equal(h.reads.length, 1, "stale 后不得继续读下一页");
    assert.equal(h.commitCalls.length, 1);
    assertSeq(h.sync.getConfirmed(), 0, "stale 不推进 confirmed");
    assert.equal(h.sync.getState(), 0, "stale 丢弃本页投影");
});

test("逐页提交：blocked 页从 start() 直接抛出，先前已提交页保持已确认", async () => {
    const wm = watermark({ headSeq: 3 });
    const h = harness({
        commitPerPage: true,
        pages: [page([envelope(1), envelope(2)], 2, wm, true), page([envelope(3, "blocked-field")], 3, wm, false)],
        head: wm,
    });

    await assert.rejects(
        () => h.sync.start(),
        (error: unknown) => error instanceof EventSyncBlockedError,
    );

    assert.equal(h.commitCalls.length, 1, "第一页已按页提交");
    assertSeq(h.sync.getConfirmed(), 2);
    assert.equal(h.sync.getState(), 3, "第二页整页丢弃，不做部分安装");
});

test("逐页提交：全 ignored 页仍按页提交并推进确认", async () => {
    const wm = watermark({ headSeq: 2 });
    const h = harness({
        commitPerPage: true,
        pages: [page([envelope(1, "ignored-order"), envelope(2, "ignored-order")], 2, wm, false)],
        head: wm,
    });

    await h.sync.start();

    assert.equal(h.commitCalls.length, 1, "全 ignored 也是非空页，必须提交");
    const input = h.commitCalls[0];
    assert.equal(input.events.length, 2);
    assert.equal(
        input.events.every((event) => event.type === "ignored-order"),
        true,
    );
    assertSeq(input.cursor, 2, "确认取本页最后一个已消费事件位点");
    assertSeq(h.sync.getConfirmed(), 2, "ignored 不得阻塞确认推进");
    assert.equal(h.sync.getState(), 0, "ignored 不改投影");
});

test("逐页提交：零事件完成页仍收口提交一次，不重装投影、不越界推进", async () => {
    const wm = watermark({ headSeq: 2 });
    const h = harness({
        commitPerPage: true,
        pages: [page([envelope(1), envelope(2)], 2, wm, false), page([], 2, wm, false)],
        head: wm,
        repeatLast: false,
    });
    const notified: number[] = [];
    h.sync.onEvent((event) => notified.push(event.seq));

    await h.sync.start();
    assert.equal(h.commitCalls.length, 1, "首轮事件页按页提交");
    assert.deepEqual(notified, [1, 2]);

    await h.sync.resume({ seq: 2 });

    assert.equal(h.commitCalls.length, 2, "零行≠无事可做：完成核对必须落一次提交");
    const closing = h.commitCalls[1];
    assert.deepEqual(closing.events, [], "收口提交不带事件");
    assert.equal(closing.watermark.headSeq, 2, "水位取该页顶层四要素");
    assert.equal(closing.watermark.revision, 0);
    assertSeq(closing.cursor, 2, "收口位点不前进");
    assert.equal(closing.state, 3, "收口不重装投影");
    assert.deepEqual(notified, [1, 2], "零事件页不得重复通知/安装");
    assertSeq(h.sync.getConfirmed(), 2, "收口不得越界推进");
    assert.equal(h.sync.getState(), 3);
    assert.equal(h.sync.checkFreshness().caughtUp, true);
});

test("逐页提交：零事件页顶层水位超前已消费位点=协议异常，抛 EventSyncPageInconsistentError 且零提交", async () => {
    const h = harness({
        commitPerPage: true,
        pages: [page([], 3, watermark({ headSeq: 3 }), false)],
        head: watermark({ headSeq: 3 }),
        repeatLast: false,
    });

    await assert.rejects(
        () => h.sync.start(),
        (error: unknown) => {
            assert.ok(error instanceof EventSyncPageInconsistentError, "必须抛专用协议异常，不得只留 caughtUp=false");
            assert.equal(error.name, "EventSyncPageInconsistentError");
            assert.equal(error.scopeKey, "test-domain|s|v1", "错误带隔离键供诊断");
            assert.equal(error.headSeq, 3, "错误带页顶层权威位点");
            assert.equal(error.after.seq, 0, "错误带本次读取位点");
            assert.equal(error.watermark.headSeq, 3);
            return true;
        },
    );

    assert.equal(h.commitCalls.length, 0, "协议异常不得提交");
    assertSeq(h.sync.getConfirmed(), 0, "零事件页不得推进确认");
    assert.equal(h.sync.getState(), 0);
    const fresh = h.sync.checkFreshness();
    assertSeq(fresh.target, 3);
    assert.equal(fresh.caughtUp, false, "零行不等于已追平");
});

test("逐页提交：零事件页顶层水位落后于已读位点=陈旧页，静默不收口且不抛错", async () => {
    const wm = watermark({ headSeq: 3 });
    const h = harness({
        commitPerPage: true,
        pages: [page([envelope(1), envelope(2), envelope(3)], 3, wm, false), page([], 2, watermark({ headSeq: 2 }), false)],
        head: wm,
        repeatLast: false,
    });

    await h.sync.start();
    assert.equal(h.commitCalls.length, 1);

    await h.sync.resume({ seq: 3 });

    assert.equal(h.commitCalls.length, 1, "陈旧零事件页不得收口提交");
    assertSeq(h.sync.getConfirmed(), 3, "确认水位不得倒退");
    assert.equal(h.sync.getState(), 6);
});

test("逐页提交：零事件页顶层 revision 落后于已确认四要素时不得收口", async () => {
    const wm = watermark({ headSeq: 2, revision: 5 });
    const h = harness({
        commitPerPage: true,
        pages: [page([envelope(1), { ...envelope(2), revision: 9 }], 2, wm, false), page([], 2, watermark({ headSeq: 2, revision: 4 }), false)],
        head: wm,
        repeatLast: false,
    });

    await h.sync.start();
    assert.equal(h.commitCalls.length, 1, "事件页按页提交");
    assert.equal(h.commitCalls[0].watermark.revision, 9);

    await h.sync.resume({ seq: 2 });

    assert.equal(h.commitCalls.length, 1, "陈旧页不得用更旧的四要素覆盖已确认水位");
    assert.equal(h.sync.getConfirmed().revision, 9);
});

test("调度器路径失败不静默：onError 收到错误，定时回调不产生未处理拒绝", async () => {
    const wm = watermark({ headSeq: 2 });
    const scheduler: { run: (() => Promise<void>) | null } = { run: null };
    const errors: unknown[] = [];
    const h = harness({
        pages: [page([envelope(1), envelope(2)], 2, wm, true)],
        head: wm,
        maxPages: 1,
        onError: (error) => errors.push(error),
        commit: async () => {
            throw new Error("commit offline");
        },
        schedule: (callback) => {
            scheduler.run = callback;
            return 88;
        },
    });

    await h.sync.start();
    assert.equal(h.commitCalls.length, 0, "未读到流尾时批次仍在窗口内");

    const run = scheduler.run;
    assert.ok(run, "批量窗口回调必须已注入调度器");
    await run(); // 若调度器路径让错误逃逸，这里会 reject

    assert.equal(errors.length, 1, "调度器路径失败必须交给 onError");
    assert.match(String((errors[0] as Error).message), /commit offline/);
    assertSeq(h.sync.getConfirmed(), 0, "提交失败不得推进 confirmed");
    assert.equal(h.sync.getState(), 0);
    assert.equal(h.sync.checkFreshness().lastError, undefined, "注入 onError 时由调用方接管，不重复记录");
});

test("调度器路径失败未注入 onError：记录 lastError + console.error，成功提交后清除", async () => {
    const wm = watermark({ headSeq: 2 });
    const scheduler: { run: (() => Promise<void>) | null } = { run: null };
    const logged: unknown[][] = [];
    const originalConsoleError = console.error;
    let attempts = 0;
    console.error = (...args: unknown[]) => {
        logged.push(args);
    };
    try {
        const h = harness({
            pages: [page([envelope(1), envelope(2)], 2, wm, true)],
            head: wm,
            maxPages: 1,
            commit: async () => {
                attempts += 1;
                if (attempts === 1) throw new Error("commit offline");
                return { status: "committed" };
            },
            schedule: (callback) => {
                scheduler.run = callback;
                return 77;
            },
        });

        await h.sync.start();
        await scheduler.run?.();

        const failed = h.sync.checkFreshness();
        assert.ok(failed.lastError instanceof Error, "未注入 onError 时必须记录 lastError");
        assert.match((failed.lastError as Error).message, /commit offline/);
        assert.equal(logged.length, 1, "不得静默吞掉调度器路径失败");
        assertSeq(h.sync.getConfirmed(), 0);

        await h.sync.resume({ seq: 0 });
        await scheduler.run?.();

        assertSeq(h.sync.getConfirmed(), 2);
        assert.equal(h.sync.checkFreshness().lastError, undefined, "成功推进后清除上一次失败记录");
    } finally {
        console.error = originalConsoleError;
    }
});

test("调度器路径 blocked：整批丢弃、commit 零调用，EventSyncBlockedError 交给 onError", async () => {
    const wm = watermark({ headSeq: 2 });
    const scheduler: { run: (() => Promise<void>) | null } = { run: null };
    const errors: unknown[] = [];
    const h = harness({
        pages: [page([envelope(1), envelope(2, "blocked-field")], 2, wm, true)],
        head: wm,
        maxPages: 1,
        onError: (error) => errors.push(error),
        schedule: (callback) => {
            scheduler.run = callback;
            return 1;
        },
    });

    await h.sync.start();
    await scheduler.run?.();

    assert.equal(errors.length, 1);
    assert.ok(errors[0] instanceof EventSyncBlockedError, "blocked 仍抛专属错误，只是改由 onError 承接");
    assert.equal(h.commitCalls.length, 0);
    assertSeq(h.sync.getConfirmed(), 0);
    assert.equal(h.sync.getState(), 0, "前一条 applied 也不得部分安装");
});

// ===== W7 回流扩展（canvas 迁移实测缺口）：可选 head/snapshot、域注入基线、域接管 reset、提交前后两态 =====

test("log.head 可选：省略时每轮只读一页事件，不额外发 head 请求", async () => {
    const wm = watermark({ headSeq: 2 });
    const h = harness({ pages: [page([envelope(1), envelope(2)], 2, wm, false)], omitHead: true });

    await h.sync.start({ state: 0, epoch: "e1" });

    assert.equal(h.headCalls, 0, "无 head() 时不得尝试读取");
    assert.equal(h.reads.length, 1, "每次触发只发一次事件页请求");
    assertSeq(h.sync.getConfirmed(), 2);
});

test("InitialState 注入：不读 snapshot，基线 / 续传位点由域给出", async () => {
    const wm = watermark({ headSeq: 6, revision: 6 });
    const h = harness({ pages: [page([envelope(5), envelope(6)], 6, wm, false)], omitHead: true, omitSnapshot: true });

    await h.sync.resume({ seq: 4, revision: 4 }, { state: 100, epoch: "e1" });

    assert.equal(h.snapshotCalls, 0, "注入基线后禁止回读快照");
    assert.deepEqual(h.reads, [{ seq: 4, revision: 4 }], "confirmed 起点=注入 cursor");
    assert.equal(h.commitCalls[0]!.previousState, 100, "首屏构造基=注入基线");
    assert.equal(h.sync.getEpoch(), "e1");
    assert.equal(h.sync.getState(), 111);
});

test("无 snapshot 且无 InitialState：start() 抛配置错误，不以空壳基线冒充", async () => {
    const h = harness({ pages: [page([], 0, watermark(), false)], omitSnapshot: true, omitHead: true });

    await assert.rejects(() => h.sync.start(), /快照通道/);
    assert.equal(h.reads.length, 0, "基线不成立时零事件消费");
    assert.equal(h.commitCalls.length, 0);
});

test("CommitInput 前后两态与完成页标志：previousState=应用前基，completed 仅流尾为真", async () => {
    const wm = watermark({ headSeq: 3 });
    const h = harness({
        pages: [page([envelope(1), envelope(2)], 2, wm, true), page([envelope(3)], 3, wm, true), page([], 3, wm, false)],
        omitHead: true,
        omitSnapshot: true,
        commitPerPage: true,
    });

    await h.sync.resume({ seq: 0 }, { state: 0, epoch: "e1" });

    assert.equal(h.commitCalls.length, 3);
    assert.equal(h.commitCalls[0]!.previousState, 0, "首页构造基=注入基线");
    assert.equal(h.commitCalls[0]!.completed, false);
    assert.equal(h.commitCalls[1]!.previousState, 3, "次页构造基=上页 apply 结果");
    assert.equal(h.commitCalls[1]!.completed, false);
    assert.equal(h.commitCalls[2]!.events.length, 0);
    assert.equal(h.commitCalls[2]!.previousState, 6);
    assert.equal(h.commitCalls[2]!.state, 6, "零事件完成页前后两态相同");
    assert.equal(h.commitCalls[2]!.completed, true, "仅流尾页 completed=true");
});

test("CommitOutcome.state 回交：域规范化态成为下一页构造基与 getState()", async () => {
    const wm = watermark({ headSeq: 2 });
    const h = harness({
        pages: [page([envelope(1)], 1, wm, true), page([envelope(2)], 2, wm, false)],
        omitHead: true,
        omitSnapshot: true,
        commitPerPage: true,
        commit: async (input) => ({ status: "committed" as const, state: input.state * 10 }),
    });

    await h.sync.resume({ seq: 0 }, { state: 1, epoch: "e1" });

    assert.equal(h.commitCalls[1]!.previousState, 20, "第二页基=第一页回交的规范态");
    assert.equal(h.sync.getState(), 220);
    assert.equal(h.sync.checkFreshness().confirmed.seq, 2);
});

test("onResetRequired：四态 reset 由域接管，在 lockKey 锁回调内执行且零提交、零快照", async () => {
    const wm = watermark({ headSeq: 9 });
    const h = harness({
        pages: [page([], 0, wm, false, "epochMismatch")],
        omitHead: true,
        omitSnapshot: true,
        onResetRequired: () => {},
    });

    await h.sync.resume({ seq: 3 }, { state: 0, epoch: "e1" });

    assert.equal(h.resetRequests.length, 1);
    assert.equal(h.resetRequests[0]!.reason, "page-classification");
    assert.equal(h.resetRequests[0]!.catchUp, "epochMismatch");
    assert.equal(h.snapshotCalls, 0, "域接管后不得再回退快照");
    assert.equal(h.commitCalls.length, 0);
    assert.deepEqual(h.lockLog, ["enter:test-domain|s|v1", "reset-handler", "exit:test-domain|s|v1"], "reset 处理器在锁内执行");
});

test("onResetRequired 抛错：整轮失败上抛，确认不推进、零提交", async () => {
    const h = harness({
        pages: [page([], 0, watermark({ headSeq: 9 }), false, "resetRequired")],
        omitHead: true,
        omitSnapshot: true,
        onResetRequired: () => {
            throw new Error("reset seam failed");
        },
    });

    await assert.rejects(() => h.sync.resume({ seq: 3 }, { state: 0, epoch: "e1" }), /reset seam failed/);
    assert.equal(h.commitCalls.length, 0);
    assertSeq(h.sync.getConfirmed(), 3);
});
