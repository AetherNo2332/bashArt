// F3-4 task-result parity：前后端都从 capability manifest 的 taskContract 读取，
// 测试不再维护第二份硬编码镜像清单。漂移由 golden 守卫与下方断言共同发现。
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { expect, test } from "bun:test";
import { getTaskContract, isTaskResultKey } from "@/lib/canvas/capability-manifest";
import { isCanvasTaskResultKey, rebaseCanvasLocalEdits } from "../src/lib/canvas/canvas-sync-rebase";
import { CanvasNodeType } from "../src/types/canvas";
import type { CanvasProject } from "../src/stores/canvas/use-canvas-store";
import type { CanvasNodeMetadata } from "../src/types/canvas";

const frontSource = readFileSync(fileURLToPath(new URL("../src/lib/canvas/canvas-sync-rebase.ts", import.meta.url)), "utf8");
const backendSource = readFileSync(fileURLToPath(new URL("../../backend/internal/canvas/operations_field_fence.go", import.meta.url)), "utf8");

test("F3-4 task contract 来自 manifest，前后端生产代码不再写死镜像清单", () => {
    const contract = getTaskContract();
    expect(contract.fencePath).toBe("metadata.taskId");
    expect(contract.timestampPath).toBe("metadata.taskUpdatedAt");
    expect(contract.prefix).toBe("task");
    expect(contract.resultKeys.length).toBeGreaterThan(0);

    for (const key of contract.resultKeys) expect(isCanvasTaskResultKey(key)).toBe(true);
    expect(isCanvasTaskResultKey(`${contract.prefix}Anything`)).toBe(true);
    expect(isCanvasTaskResultKey("custom")).toBe(false);
    expect(isTaskResultKey(`${contract.prefix}Anything`)).toBe(isCanvasTaskResultKey(`${contract.prefix}Anything`));

    // 生产侧只保留 manifest 读取口，不再出现硬编码 key 列表/前缀判断。
    expect(frontSource).toContain("isCanvasTaskResultKey");
    expect(frontSource).toContain("getTaskContract");
    expect(frontSource).not.toContain('["status", "content", "storageKey", "assetId", "richText"]');
    expect(frontSource).not.toContain('key.startsWith("task")');
    expect(backendSource).toContain("capability.TaskRules()");
    expect(backendSource).not.toContain('case "status", "content", "storageKey", "assetId", "richText":');
    expect(backendSource).not.toContain('strings.HasPrefix(key, "task")');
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

test("F3-4 前端 rebase：manifest 声明的字段随新任务结果走服务端，作者字段不受污染", () => {
    const contract = getTaskContract();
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
    const keys = [
        contract.fencePath.slice(contract.metadataPrefix.length),
        contract.timestampPath.slice(contract.metadataPrefix.length),
        `${contract.prefix}Custom`,
        ...contract.resultKeys,
    ];
    for (const key of keys) {
        expect(merged.metadata?.[key as keyof CanvasNodeMetadata]).toEqual(remote.nodes[0]!.metadata?.[key as keyof CanvasNodeMetadata]);
    }
    expect(merged.metadata?.custom).toBe("local-custom");
    expect(merged.metadata?.prompt).toBe("local-prompt");
});

test("F3-4 manifest 声明字段在服务端缺席时删除本地陈旧结果，非声明字段保持本地草稿", () => {
    const contract = getTaskContract();
    const resultKey = contract.resultKeys.find((key) => key === "assetId") ?? contract.resultKeys[0]!;
    const base = projectFixture({ taskId: "old", [resultKey]: "asset-old", custom: "baseline" }, "base");
    const remote = projectFixture({ taskId: "new", custom: "remote" }, "remote");
    const local = projectFixture({ taskId: "stale", [resultKey]: "asset-local", custom: "local" }, "local");
    const merged = rebaseCanvasLocalEdits(base, remote, local).nodes[0]!;
    expect(merged.metadata?.taskId).toBe("new");
    expect(merged.metadata?.[resultKey as keyof CanvasNodeMetadata]).toBeUndefined();
    expect(merged.metadata?.custom).toBe("local");
});
