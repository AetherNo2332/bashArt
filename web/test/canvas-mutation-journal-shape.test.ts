import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import type { CanvasOperationsRequest } from "@/services/api/user-data";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";
import {
    baselineCopy,
    getMutationBaseline,
    getMutationEditSession,
    getMutationEditVersions,
    getMutationRebaseSource,
    setMutationBaseline,
    type CanvasMutationDeliveryBuffer,
    type PendingCanvasMutation,
} from "@/lib/canvas/canvas-mutation-journal-shape";

const project = (id: string, revision: number): CanvasProject =>
    ({
        id,
        revision,
        title: id,
        createdAt: "2026-12-09T00:00:00.000Z",
        updatedAt: "2026-12-09T00:00:00.000Z",
        nodes: [],
        connections: [],
        chatSessions: [],
        activeChatId: null,
        backgroundMode: "grid",
        showImageInfo: false,
        viewport: { x: 0, y: 0, k: 1 },
        previsScenes: [],
    }) as unknown as CanvasProject;

const request: CanvasOperationsRequest = {
    mutationId: "mutation-2",
    baseRevision: 4,
    operations: [{ type: "set_field", field: "title", value: "after", beforeValue: "before" }],
};
const baseline = project("confirmed", 4);
const rebaseSource = project("rebase-source", 3);
const prepared = project("prepared", 5);
const localPrepared = project("local-prepared", 5);
const editVersions = { nodeA: 2, nodeB: 1 };
const editSession = "session-1";
const sentMutationIds = ["mutation-1"];
const remainingOperations: CanvasOperationsRequest["operations"] = [{ type: "set_field", field: "title", value: "tail", beforeValue: "after" }];
const createdAt = "2026-12-09T01:02:03.456Z";

test("解耦前后 journal 扁平 JSON 形状、字段顺序与往返结果一致", () => {
    // 解耦前：旧扁平字面量（生产写入顺序）。
    const before: PendingCanvasMutation<CanvasProject> = {
        projectId: "canvas-1",
        request,
        baseline,
        prepared,
        localPrepared,
        rebaseSource,
        editVersions,
        editSession,
        createdAt,
        sentMutationIds,
        remainingOperations,
    };
    // 解耦后：投递缓冲组 + 副本基线组，经门面展开到同一个扁平位置。
    const delivery: CanvasMutationDeliveryBuffer<CanvasProject> = {
        projectId: "canvas-1",
        request,
        prepared,
        localPrepared,
        createdAt,
        sentMutationIds,
        remainingOperations,
    };
    // 与生产三处写入一致：门面展开插在原有字段位置，序列化字段顺序不漂移。
    const after: PendingCanvasMutation<CanvasProject> = {
        projectId: delivery.projectId,
        request: delivery.request,
        ...baselineCopy({ baseline }),
        prepared: delivery.prepared,
        localPrepared: delivery.localPrepared,
        ...baselineCopy({ rebaseSource, editVersions, editSession }),
        createdAt: delivery.createdAt,
        sentMutationIds: delivery.sentMutationIds,
        remainingOperations: delivery.remainingOperations,
    };

    expect(JSON.stringify(after)).toBe(JSON.stringify(before));
    expect(JSON.parse(JSON.stringify(after))).toEqual(JSON.parse(JSON.stringify(before)));

    const restored = JSON.parse(JSON.stringify(after)) as PendingCanvasMutation<CanvasProject>;
    expect(getMutationBaseline(restored)).toEqual(baseline);
    expect(getMutationRebaseSource(restored)).toEqual(rebaseSource);
    expect(getMutationEditSession(restored)).toBe(editSession);
    expect(getMutationEditVersions(restored, editSession)).toEqual(editVersions);
    expect(restored.request).toEqual(request);
    expect(restored.prepared).toEqual(prepared);
    expect(restored.localPrepared).toEqual(localPrepared);
    expect(restored.sentMutationIds).toEqual(sentMutationIds);
    expect(restored.remainingOperations).toEqual(remainingOperations);
});

test("基线门面读写语义与原表达式等价", () => {
    const entry: PendingCanvasMutation<CanvasProject> = {
        projectId: "canvas-1",
        request,
        prepared,
        createdAt,
        ...baselineCopy({ baseline, rebaseSource, editVersions, editSession }),
    };
    expect(getMutationBaseline(entry)).toBe(baseline);
    expect(getMutationRebaseSource(entry)).toBe(rebaseSource);
    expect(getMutationEditSession(entry)).toBe(editSession);
    expect(getMutationEditVersions(entry, editSession)).toBe(editVersions);
    expect(getMutationEditVersions(entry, "other-session")).not.toBe(editVersions);
    expect(getMutationEditVersions(entry, "other-session")).toEqual({});
    expect(getMutationEditVersions(entry, editSession)).toEqual(editVersions);

    const noSession: PendingCanvasMutation<CanvasProject> = { projectId: "canvas-2", request, prepared, createdAt };
    expect(getMutationBaseline(noSession)).toBeUndefined();
    expect(getMutationRebaseSource(noSession)).toBeUndefined();
    expect(getMutationEditVersions(noSession, editSession)).toEqual({});

    setMutationBaseline(noSession, baseline);
    expect(getMutationBaseline(noSession)).toBe(baseline);
    expect(JSON.parse(JSON.stringify(noSession)).baseline).toEqual(baseline);
});

test("user-data-sync 中副本基线字段读写全部经门面", () => {
    const source = readFileSync(new URL("../src/services/user-data-sync.ts", import.meta.url), "utf8");
    // 直接属性访问（含 ?.）为零；所有读取只能落在 canvas-mutation-journal-shape 门面内。
    expect(source).not.toMatch(/\.(baseline|rebaseSource|editVersions|editSession)\b/);
    expect(source.match(/getMutationBaseline\(/g)?.length ?? 0).toBeGreaterThanOrEqual(5);
    // 三处构造点共 5 次基线组写入（1 + 2 + 2），全部经 baselineCopy 展开。
    expect(source.match(/baselineCopy\(/g)?.length ?? 0).toBe(5);
    expect(source).toContain("getMutationRebaseSource(");
    expect(source).toContain("getMutationEditSession(");
    expect(source).toContain("getMutationEditVersions(");
    // acknowledgedProjects 只加语义注释，保留变量名与链路。
    expect(source).toContain("let acknowledgedProjects = new Map<string, CanvasProject>();");
});
