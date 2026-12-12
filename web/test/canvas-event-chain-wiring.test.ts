// F3 前端事件链接线测试：receipt ACK/operationId 去重、页内聚合、水位早退与
// after=checkpoint.eventSeq 增量语义。只新增测试，不改生产代码/并发热区。
import { afterEach, beforeEach, expect, test } from "bun:test";
import { matchCanvasReceiptSelfAck } from "../src/services/canvas-mutation-batches";
import { acknowledgeCanvasWriteReceipt } from "../src/services/user-data-sync";
import { mergeCanvasChangeSets, type CanvasChangeSet } from "../src/lib/canvas/canvas-changes";
import {
    consumeCanvasEvents,
    disposeCanvasEventCatchUps,
    isWatermarkCovered,
    type CanvasCommitInput,
    type CanvasConfirmCheckpoint,
    type CanvasConfirmPairStore,
    type CanvasEventDto,
    type CanvasEventPageDto,
    type CanvasEventPageQuery,
} from "../src/services/canvas-event-consumer";
import { useCanvasStore, type CanvasProject } from "../src/stores/canvas/use-canvas-store";

function receiptDto(overrides: Partial<CanvasEventDto> = {}): CanvasEventDto {
    return {
        eventSeq: 7,
        documentEpoch: "e1",
        revision: 2,
        operationId: "mut-7",
        // 毒药数据：ACK 路径一旦误安装 changes，字段级断言立即失败。
        changes: { entities: [{ key: "node:n1", value: { id: "n1", title: "receipt 标题" } }], fields: { title: { value: "receipt 标题" } } },
        occurredAt: "2026-12-10T00:00:00.000Z",
        ...overrides,
    };
}

const projectFixture = (): CanvasProject =>
    ({
        id: "canvas",
        title: "本地草稿",
        revision: 1,
        createdAt: "2026-12-10T00:00:00.000Z",
        updatedAt: "2026-12-10T00:00:00.000Z",
        nodes: [],
        connections: [],
        chatSessions: [],
        activeChatId: null,
        backgroundMode: "grid",
        showImageInfo: false,
        viewport: { x: 0, y: 0, k: 1 },
        previsScenes: [],
    }) as unknown as CanvasProject;

const pageFixture = (partial: Partial<CanvasEventPageDto> = {}): CanvasEventPageDto => ({
    canvasId: "canvas",
    documentEpoch: "e1",
    revision: 1,
    eventSeq: 1,
    events: [],
    nextCursor: null,
    catchUpState: "contiguous",
    ...partial,
});

const eventFixture = (seq: number, changes: CanvasChangeSet = { entities: [] }): CanvasEventDto => ({
    eventSeq: seq,
    documentEpoch: "e1",
    revision: seq,
    operationId: `op-${seq}`,
    changes,
    occurredAt: "2026-12-10T00:00:00.000Z",
});

const checkpointFixture = (eventSeq: number): CanvasConfirmCheckpoint => ({
    canvasId: "canvas",
    documentEpoch: "e1",
    revision: eventSeq,
    eventSeq,
    generation: 2,
    baseline: { builtAtSeq: eventSeq, contentHash: "hash" },
});

function fakePersist(checkpoint: CanvasConfirmCheckpoint | null, baseline: CanvasProject) {
    const commits: CanvasCommitInput[] = [];
    const store: CanvasConfirmPairStore = {
        load: async () => ({
            checkpoint,
            paired: checkpoint ? { remoteContentHash: "hash", builtAtSeq: checkpoint.eventSeq, content: baseline, anchored: true } : null,
            survivor: null,
            expected: { generation: checkpoint?.generation ?? 0, identity: "" },
            degraded: false,
        }),
        commit: async (input) => {
            commits.push(input);
            return {
                status: "committed" as const,
                persisted: true,
                generation: (checkpoint?.generation ?? 0) + 1,
                checkpoint: { ...input.watermark, generation: (checkpoint?.generation ?? 0) + 1, baseline: { builtAtSeq: input.builtAtSeq, contentHash: input.contentHash } },
            };
        },
        persistenceAvailable: () => true,
    };
    return { store, commits };
}

function depsFor(pages: CanvasEventPageDto[], persist: CanvasConfirmPairStore, queries: Array<{ after: number; epoch?: string }>) {
    let applied = 0;
    return {
        scope: () => "scope-f3",
        epochProvider: () => 1,
        now: () => 1,
        fetcher: async (_canvasId: string, query: CanvasEventPageQuery): Promise<CanvasEventPageDto> => {
            queries.push({ after: query.after, epoch: query.epoch });
            const next = pages.shift();
            if (!next) throw new Error("无更多预置页");
            return next;
        },
        apply: (project: CanvasProject) => {
            applied += 1;
            return { project: { ...project, title: `p${applied}` }, applied: 1, ignored: 0, ignoredDetails: { entities: 0, fields: 0, order: 0, recreated: 0 } };
        },
        persist,
        acceptProjection: async () => {},
        bootstrapProject: async () => projectFixture(),
    };
}

beforeEach(() => {
    disposeCanvasEventCatchUps();
    useCanvasStore.setState({ projects: [projectFixture()] });
});

afterEach(() => {
    disposeCanvasEventCatchUps();
    useCanvasStore.setState({ projects: [] });
});

test("F3-1 receipt 可作 ACK：operationId 等值 + epoch 一致才收尾，去重后不产生第二次 WS 动作", () => {
    const acks: Array<[string, string]> = [];
    const delivered = new Set<string>();
    const onSelfAck = (canvasId: string, matchedOperationIds: readonly string[]) => {
        for (const id of matchedOperationIds) {
            if (delivered.has(id)) continue; // journal 侧按 operationId 去重
            delivered.add(id);
            acks.push([canvasId, id]);
        }
    };
    const deps = { assertSession: () => {}, baselineDocumentEpoch: "e1", onSelfAck };

    expect(acknowledgeCanvasWriteReceipt("canvas", receiptDto(), ["mut-1", "mut-7"], deps)).toBe(true);
    expect(acks).toEqual([["canvas", "mut-7"]]);

    // 同一 receipt 重放：纯判定幂等返回同一 operationId，去重后无新增收尾。
    const replay = matchCanvasReceiptSelfAck(receiptDto(), ["mut-1", "mut-7"], "e1");
    expect(replay).toBe("mut-7");
    onSelfAck("canvas", [replay!]);
    expect(acks).toEqual([["canvas", "mut-7"]]);

    const project = useCanvasStore.getState().openProject("canvas")!;
    expect(project.title).toBe("本地草稿");
    expect(project.nodes).toEqual([]); // receipt.changes 从不安装
});

test("F3-1 非本批 operationId / 异 epoch / 幂等重放无回执：不伪造 ACK", () => {
    const acks: string[] = [];
    const deps = { assertSession: () => {}, baselineDocumentEpoch: "e1", onSelfAck: (_id: string, ids: readonly string[]) => acks.push(...ids) };
    expect(acknowledgeCanvasWriteReceipt("canvas", receiptDto({ operationId: "other" }), ["mut-7"], deps)).toBe(false);
    expect(acknowledgeCanvasWriteReceipt("canvas", receiptDto({ documentEpoch: "e2" }), ["mut-7"], deps)).toBe(false);
    expect(acknowledgeCanvasWriteReceipt("canvas", null, ["mut-7"], deps)).toBe(false);
    expect(matchCanvasReceiptSelfAck(receiptDto(), [], "e1")).toBeNull();
    expect(acks).toEqual([]);
});

test("F3-2 页内聚合按事件顺序折叠：同键后到覆盖、序列取最后定义值、不改入参", () => {
    const first: CanvasChangeSet = {
        entities: [{ key: "node:1", value: { id: "1", title: "A" } }],
        fields: { title: { value: "A" } },
        nodeOrder: ["1", "2"],
        recreatedEntities: { "node:1": true },
    };
    const second: CanvasChangeSet = {
        entities: [{ key: "node:2", delete: true }],
        fields: { title: { value: "B" } },
        connectionOrder: ["c1"],
    };
    const merged = mergeCanvasChangeSets([first, second]);
    expect(merged).toEqual({
        entities: [first.entities[0], second.entities[0]],
        fields: { title: { value: "B" } },
        nodeOrder: ["1", "2"],
        connectionOrder: ["c1"],
        recreatedEntities: { "node:1": true },
    });
    expect(merged.fields).not.toBe(second.fields);
    expect(first.fields).toEqual({ title: { value: "A" } });
    expect(mergeCanvasChangeSets([])).toEqual({ entities: [] });
});

test("F3-2 水位早退只在同 epoch 且 seq≤确认位点时成立", () => {
    const committed = checkpointFixture(5);
    expect(isWatermarkCovered({ documentEpoch: "e1", eventSeq: 5 }, committed)).toBe(true);
    expect(isWatermarkCovered({ documentEpoch: "e1", eventSeq: 4 }, committed)).toBe(true);
    expect(isWatermarkCovered({ documentEpoch: "e1", eventSeq: 6 }, committed)).toBe(false);
    expect(isWatermarkCovered({ documentEpoch: "e2", eventSeq: 1 }, committed)).toBe(false);
    expect(isWatermarkCovered({ documentEpoch: "e1" }, committed)).toBe(false);
    expect(isWatermarkCovered({ documentEpoch: "e1", eventSeq: 1 }, null)).toBe(false);
});

test("F3-2 增量语义：续传 after=确认 eventSeq+epoch；零行且水位未达不得判为同步完成", async () => {
    const fp = fakePersist(null, projectFixture());
    const queries: Array<{ after: number; epoch?: string }> = [];
    await consumeCanvasEvents(
        "canvas",
        depsFor([pageFixture({ eventSeq: 1, events: [eventFixture(1)], nextCursor: "1" }), pageFixture({ eventSeq: 2, events: [eventFixture(2)], nextCursor: null })], fp.store, queries),
    );
    expect(queries).toEqual([{ after: 0, epoch: undefined }, { after: 1, epoch: "e1" }]);
    expect(fp.commits.at(-1)!.watermark.eventSeq).toBe(2);

    // 重载等价：以确认位点续起，after 必须等于持久化 eventSeq 且携带确认 epoch。
    const persisted = fp.commits.at(-1)!;
    const fp2 = fakePersist(checkpointFixture(2), persisted.content);
    const queries2: Array<{ after: number; epoch?: string }> = [];
    await consumeCanvasEvents("canvas", depsFor([pageFixture({ events: [], eventSeq: 2, revision: 2, nextCursor: null })], fp2.store, queries2));
    expect(queries2).toEqual([{ after: 2, epoch: "e1" }]);
    expect(fp2.commits.at(-1)!.watermark.eventSeq).toBe(2); // 零行幂等页不推进水位

    // 零行但权威水位高于 after=2：协议异常，禁止确认推进。
    const fp3 = fakePersist(checkpointFixture(2), persisted.content);
    const queries3: Array<{ after: number; epoch?: string }> = [];
    const error = await consumeCanvasEvents("canvas", depsFor([pageFixture({ events: [], eventSeq: 5, revision: 5, nextCursor: null })], fp3.store, queries3)).then(
        () => undefined,
        (caught: unknown) => caught,
    );
    expect((error as Error).message).toBe("画布事件页与权威水位不一致");
    expect(queries3).toEqual([{ after: 2, epoch: "e1" }]);
    expect(fp3.commits).toHaveLength(0);
});
