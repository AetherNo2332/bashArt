// F3-4 task-result 前后端镜像清单 parity（纯测试断言，漂移即失败、不改生产代码）。
// 前端：web/src/lib/canvas/canvas-sync-rebase.ts:76-86；后端：backend/internal/canvas/operations_field_fence.go:84-99。
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { expect, test } from "bun:test";
import { rebaseCanvasLocalEdits } from "../src/lib/canvas/canvas-sync-rebase";
import { CanvasNodeType } from "../src/types/canvas";
import type { CanvasProject } from "../src/stores/canvas/use-canvas-store";
import type { CanvasNodeMetadata } from "../src/types/canvas";

/** 镜像清单的唯一测试事实源：新增/删除 key 必须同步改两侧生产实现，否则下列断言失败。 */
const TASK_RESULT_KEYS = ["status", "content", "storageKey", "assetId", "richText"] as const;
const TASK_PREFIX = "task";
const BACKEND_PATH_PREFIX = "metadata.";

const frontSource = readFileSync(fileURLToPath(new URL("../src/lib/canvas/canvas-sync-rebase.ts", import.meta.url)), "utf8");
const backendSource = readFileSync(fileURLToPath(new URL("../../backend/internal/canvas/operations_field_fence.go", import.meta.url)), "utf8");

test("F3-4 镜像清单：前端 task* + 五个结果字段与后端 isTaskResultPath 逐项一致", () => {
    const frontGate = `if (!key.startsWith("${TASK_PREFIX}") && ![${TASK_RESULT_KEYS.map((key) => `"${key}"`).join(", ")}].includes(key)) continue;`;
    expect(frontSource).toContain(frontGate);

    const start = backendSource.indexOf("func isTaskResultPath");
    expect(start).toBeGreaterThan(-1);
    const end = backendSource.indexOf("\n}", start);
    const fn = backendSource.slice(start, end);
    expect(fn).toContain(`strings.CutPrefix(path, "${BACKEND_PATH_PREFIX}")`);
    expect(fn).toContain(`strings.HasPrefix(key, "${TASK_PREFIX}")`);
    expect(fn).toContain(`case ${TASK_RESULT_KEYS.map((key) => `"${key}"`).join(", ")}:`);
    const cases = [...fn.matchAll(/case\s+([^:\n]+):/g)].map((match) => match[1]);
    expect(cases).toEqual([TASK_RESULT_KEYS.map((key) => `"${key}"`).join(", ")]);
});

function projectFixture(metadata: CanvasNodeMetadata, title: string): CanvasProject {
    return {
        id: "canvas",
        title,
        revision: 1,
        createdAt: "2026-12-10T00:00:00.000Z",
        updatedAt: "2026-12-10T00:00:00.000Z",
        nodes: [{ id: "n1", type: CanvasNodeType.Image, title, position: { x: 0, y: 0 }, width: 100, height: 100, metadata }],
        connections: [],
        viewport: { x: 0, y: 0, k: 1 },
    } as unknown as CanvasProject;
}

test("F3-4 前端 rebase：镜像字段随新任务结果走服务端，作者字段不受污染", () => {
    const base = projectFixture(
        {
            taskId: "old-task",
            taskUpdatedAt: "2026-12-10T00:00:01.000Z",
            taskCustom: "old-task-value",
            status: "running",
            content: "old-content",
            storageKey: "storage:old",
            assetId: "asset-old",
            richText: { type: "doc", content: "old" },
            custom: "baseline-custom",
            prompt: "baseline-prompt",
        },
        "base title",
    );
    const remote = projectFixture(
        {
            taskId: "new-task",
            taskUpdatedAt: "2026-12-10T00:00:02.000Z",
            taskCustom: "new-task-value",
            status: "succeeded",
            content: "new-content",
            storageKey: "storage:new",
            assetId: "asset-new",
            richText: { type: "doc", content: "new" },
            custom: "remote-custom",
            // 服务端未改作者字段：并发 rebase 的文本合并应保留本地草稿。
            prompt: "baseline-prompt",
        },
        "base title",
    );
    const local = projectFixture(
        {
            taskId: "stale-local",
            taskUpdatedAt: "2026-12-09T00:00:00.000Z",
            taskCustom: "local-task-value",
            status: "failed",
            content: "local-content",
            storageKey: "storage:local",
            assetId: "asset-local",
            richText: { type: "doc", content: "local" },
            custom: "local-custom",
            prompt: "local-prompt",
        },
        "local title",
    );

    const merged = rebaseCanvasLocalEdits(base, remote, local).nodes[0]!;
    expect(merged.title).toBe("local title");
    for (const key of ["taskId", "taskUpdatedAt", "taskCustom", ...TASK_RESULT_KEYS] as const) {
        expect(merged.metadata?.[key]).toEqual(remote.nodes[0]!.metadata?.[key]);
    }
    expect(merged.metadata?.custom).toBe("local-custom");
    expect(merged.metadata?.prompt).toBe("local-prompt");
});

test("F3-4 镜像字段在服务端缺席时删除本地陈旧结果，非镜像字段保持本地草稿", () => {
    const base = projectFixture({ taskId: "old", assetId: "asset-old", custom: "baseline" }, "base");
    const remote = projectFixture({ taskId: "new", custom: "remote" }, "remote");
    const local = projectFixture({ taskId: "stale", assetId: "asset-local", custom: "local" }, "local");
    const merged = rebaseCanvasLocalEdits(base, remote, local).nodes[0]!;
    expect(merged.metadata?.taskId).toBe("new");
    expect(merged.metadata?.assetId).toBeUndefined();
    expect(merged.metadata?.custom).toBe("local");
});
