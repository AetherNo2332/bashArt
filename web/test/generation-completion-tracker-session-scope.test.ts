import { beforeEach, describe, expect, test } from "bun:test";

import { beginUserSession } from "../src/lib/user-scope";
import type { GenerationTask } from "../src/services/api/task-center";
import { forgetGenerationTask, observeGenerationTaskStatus, staleActiveGenerationTaskIds, subscribeGenerationTaskSuccess } from "../src/services/generation-completion-tracker";

function task(id: string, status: GenerationTask["status"]): GenerationTask {
    return {
        id,
        type: "image_text_to_image",
        status,
        prompt: id,
        attempts: 1,
        createdAt: "2026-12-08T00:00:00.000Z",
        updatedAt: "2026-12-08T00:00:00.000Z",
    };
}

describe("生成完成跟踪按 SessionScope 隔离", () => {
    beforeEach(() => {
        beginUserSession("bootstrap");
    });

    test("切号后旧会话任务不再通知", () => {
        beginUserSession("user-a");
        const notified: string[] = [];
        const unsubscribe = subscribeGenerationTaskSuccess((task) => notified.push(task.id));
        try {
            // 同会话内照常通知，确保后面的隔离断言不是空断言。
            observeGenerationTaskStatus(task("tracker-current-task", "running"));
            observeGenerationTaskStatus(task("tracker-current-task", "succeeded"));
            expect(notified).toEqual(["tracker-current-task"]);

            observeGenerationTaskStatus(task("tracker-switch-task", "running"));
            beginUserSession("user-b");
            observeGenerationTaskStatus(task("tracker-switch-task", "succeeded"));
            expect(notified).toEqual(["tracker-current-task"]);
        } finally {
            unsubscribe();
            forgetGenerationTask("tracker-current-task");
            forgetGenerationTask("tracker-switch-task");
        }
    });

    test("同账号重新登录（generation 递增）旧任务被隔离", () => {
        const first = beginUserSession("user-a");
        const notified: string[] = [];
        const unsubscribe = subscribeGenerationTaskSuccess((task) => notified.push(task.id));
        try {
            observeGenerationTaskStatus(task("tracker-relogin-task", "queued"));
            expect(staleActiveGenerationTaskIds(0, 60_000, 10)).toEqual(["tracker-relogin-task"]);

            const second = beginUserSession("user-a");
            expect(second.generation).toBeGreaterThan(first.generation);

            // 旧 generation 的条目退出低频跟踪，完成通知也不再发给新会话。
            expect(staleActiveGenerationTaskIds(0, 60_000, 10)).toEqual([]);
            observeGenerationTaskStatus(task("tracker-relogin-task", "succeeded"));
            expect(notified).toEqual([]);
        } finally {
            unsubscribe();
            forgetGenerationTask("tracker-relogin-task");
        }
    });
});
