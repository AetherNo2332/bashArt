import { beforeEach, describe, expect, test } from "bun:test";

import { StaleSessionScopeError } from "../src/lib/session-scope";
import { beginUserSession } from "../src/lib/user-scope";
import { isTaskSessionScopeCurrent } from "../src/pages/tasks/task-session-scope";
import { listGenerationTasks, queryGenerationTask, type GenerationTask, type GenerationTaskListDependencies, type GenerationTaskQueryDependencies } from "../src/services/api/task-center";

function task(id: string): GenerationTask {
    return {
        id,
        type: "video_text_to_video",
        status: "succeeded",
        prompt: id,
        attempts: 1,
        createdAt: "2026-12-06T00:00:00.000Z",
        updatedAt: "2026-12-06T00:00:00.000Z",
    };
}

function deferred<T>() {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>((next) => {
        resolve = next;
    });
    return { promise, resolve };
}

describe("任务中心请求按 SessionScope 隔离", () => {
    beforeEach(() => {
        beginUserSession("bootstrap");
    });

    test("列表请求返回前切号时丢弃响应", async () => {
        beginUserSession("user-a");
        const response = deferred<{ tasks: GenerationTask[] }>();
        const dependencies: GenerationTaskListDependencies = {
            listBackendPage: () => response.promise,
        };

        const pending = listGenerationTasks(30, undefined, dependencies);
        beginUserSession("user-b");
        response.resolve({ tasks: [task("task-a")] });

        await expect(pending).rejects.toBeInstanceOf(StaleSessionScopeError);
    });

    test("分页响应到达前切号时不再读取下一页", async () => {
        beginUserSession("user-a");
        let calls = 0;
        const dependencies: GenerationTaskListDependencies = {
            listBackendPage: async () => {
                calls += 1;
                beginUserSession("user-b");
                return { tasks: [task("task-a")], nextCursor: "page-2" };
            },
        };

        await expect(listGenerationTasks(30, undefined, dependencies)).rejects.toBeInstanceOf(StaleSessionScopeError);
        expect(calls).toBe(1);
    });

    test("详情请求返回前切号时丢弃响应", async () => {
        beginUserSession("user-a");
        const response = deferred<GenerationTask>();
        const dependencies: GenerationTaskQueryDependencies = {
            get: () => response.promise,
        };

        const pending = queryGenerationTask("task-a", undefined, dependencies);
        beginUserSession("user-b");
        response.resolve(task("task-a"));

        await expect(pending).rejects.toBeInstanceOf(StaleSessionScopeError);
    });

    test("会话未失效时列表和详情照常返回", async () => {
        beginUserSession("user-a");
        const dependencies: GenerationTaskListDependencies = {
            listBackendPage: async () => ({ tasks: [task("task-a")] }),
        };
        const detailDependencies: GenerationTaskQueryDependencies = {
            get: async () => task("task-a"),
        };

        await expect(listGenerationTasks(30, undefined, dependencies)).resolves.toEqual([task("task-a")]);
        await expect(queryGenerationTask("task-a", undefined, detailDependencies)).resolves.toEqual(task("task-a"));
    });

    test("页面尚未建立会话快照时保持既有行为", () => {
        expect(isTaskSessionScopeCurrent(null)).toBe(true);
    });
});
