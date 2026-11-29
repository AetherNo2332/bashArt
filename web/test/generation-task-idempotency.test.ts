import { describe, expect, test } from "bun:test";

import { prepareBackendGenerationTask, runBackendGenerationTask, runBackendGenerationTaskBatch, submitBackendGenerationTask } from "../src/services/api/generation-task";
import { createGenerationRetryContext, resetGenerationTaskMetadata, resolveNodeRetryContext } from "../src/lib/canvas/canvas-project-generation";
import type { GenerationTask } from "../src/services/api/task-center";
import { defaultConfig, type AiConfig } from "../src/stores/use-config-store";

function logicalImageConfig(): AiConfig {
    return {
        ...defaultConfig,
        model: "logical::image-1",
        imageModel: "logical::image-1",
        channels: [
            {
                id: "ch-1",
                name: "test",
                apiFormat: "openai",
                interfaceType: "openai-image",
                baseUrl: "https://example.com/v1",
                apiKey: "",
                model: "image-1",
                models: ["image-1"],
                modelCosts: [{ model: "image-1", capability: "image", logicalModelId: "logical-image-1" }],
            },
        ],
    };
}

function fakeTask(id: string): GenerationTask {
    return {
        id,
        type: "canvas_image",
        status: "succeeded",
        prompt: "p",
        attempts: 1,
        createdAt: "2026-11-28T00:00:00Z",
        updatedAt: "2026-11-28T00:00:00Z",
        resultJson: JSON.stringify({ mode: "image", images: [{ dataUrl: "data:image/png;base64,AA==" }] }),
    };
}

describe("generation task idempotency", () => {
    test("runBackendGenerationTask and submitBackendGenerationTask generate per-submission idempotencyKey", async () => {
        const createdInputs: Array<Parameters<typeof runBackendGenerationTask>[1]> = [];
        const captured: Array<{ idempotencyKey?: string; clientOperationId?: string; metadata?: Record<string, unknown> }> = [];
        let seq = 0;
        const deps = {
            createId: () => `uuid-${++seq}`,
            createTask: async (input: { idempotencyKey?: string; clientOperationId?: string; input?: Record<string, unknown> }) => {
                captured.push({
                    idempotencyKey: input.idempotencyKey,
                    clientOperationId: input.clientOperationId,
                    metadata: input.input?.metadata as Record<string, unknown> | undefined,
                });
                return fakeTask(`task-${seq}`);
            },
            waitTask: async (id: string) => fakeTask(id),
        };
        void createdInputs;

        await runBackendGenerationTask({ mode: "image", prompt: "hello", config: logicalImageConfig() }, deps);
        await submitBackendGenerationTask({ mode: "image", prompt: "hello", config: logicalImageConfig() }, deps);
        await runBackendGenerationTask({ mode: "image", prompt: "hello", config: logicalImageConfig(), clientOperationId: "explicit-op-1" }, deps);

        expect(captured[0].idempotencyKey).toBe("gen:uuid-1");
        expect(captured[0].metadata?.clientOperationId).toBe("gen:uuid-1");
        expect(captured[1].idempotencyKey).toBe("gen:uuid-2");
        expect(captured[2].idempotencyKey).toBe("explicit-op-1");
        expect(captured[2].metadata?.clientOperationId).toBe("explicit-op-1");
    });

    test("runBackendGenerationTaskBatch assigns distinct keys per item and honors retryContextsByBatchIndex", async () => {
        const keys: Array<string | undefined> = [];
        let seq = 0;
        const deps = {
            createId: () => `batch-${++seq}`,
            createTask: async (input: { idempotencyKey?: string }) => {
                keys.push(input.idempotencyKey);
                return fakeTask(`task-${keys.length}`);
            },
            waitTask: async (id: string) => fakeTask(id),
        };

        await runBackendGenerationTaskBatch({ mode: "image", prompt: "hello", config: logicalImageConfig(), count: 3 }, deps);
        expect(keys).toEqual(["gen:batch-1:0", "gen:batch-1:1", "gen:batch-1:2"]);

        keys.length = 0;
        await runBackendGenerationTaskBatch(
            {
                mode: "image",
                prompt: "hello",
                config: logicalImageConfig(),
                count: 2,
                retryContextsByBatchIndex: [
                    { retryOf: "t-1", attemptGroupId: "g-1", clientOperationId: "retry:aaa" },
                    { retryOf: "t-2", attemptGroupId: "g-1", clientOperationId: "retry:bbb" },
                ],
            },
            deps,
        );
        expect(keys).toEqual(["retry:aaa", "retry:bbb"]);
    });

    test("prepareBackendGenerationTask omits idempotencyKey when clientOperationId is not provided", async () => {
        const prepared = await prepareBackendGenerationTask({ mode: "image", prompt: "hello", config: logicalImageConfig() });
        expect(prepared.idempotencyKey).toBeUndefined();
    });

    test("preserves deterministic retry clientOperationId while rotating regenerate clientOperationId", async () => {
        const captured: Array<{ idempotencyKey?: string; clientOperationId?: string; retryOf?: string; attemptGroupId?: string }> = [];
        let seq = 0;
        const deps = {
            createId: () => `regen-${++seq}`,
            createTask: async (input: { idempotencyKey?: string; clientOperationId?: string; input?: Record<string, unknown> }) => {
                const metadata = (input.input?.metadata as Record<string, unknown> | undefined) ?? {};
                captured.push({
                    idempotencyKey: input.idempotencyKey,
                    clientOperationId: input.clientOperationId,
                    retryOf: metadata.retryOf as string | undefined,
                    attemptGroupId: metadata.attemptGroupId as string | undefined,
                });
                return fakeTask(`task-${seq}`);
            },
            waitTask: async (id: string) => fakeTask(id),
        };

        const retryA = await createGenerationRetryContext("failed-task-1");
        const retryB = await createGenerationRetryContext("failed-task-1");
        expect(retryA.clientOperationId).toBe(retryB.clientOperationId);

        await runBackendGenerationTask({ mode: "image", prompt: "hello", config: logicalImageConfig(), ...retryA }, deps);
        await runBackendGenerationTask({ mode: "image", prompt: "hello", config: logicalImageConfig(), ...retryB }, deps);
        await runBackendGenerationTask({ mode: "image", prompt: "hello", config: logicalImageConfig() }, deps);
        await runBackendGenerationTask({ mode: "image", prompt: "hello", config: logicalImageConfig() }, deps);

        expect(captured[0].clientOperationId).toBe(retryA.clientOperationId);
        expect(captured[1].clientOperationId).toBe(retryA.clientOperationId);
        expect(captured[0].retryOf).toBe("failed-task-1");
        expect(captured[2].clientOperationId).toBe("gen:regen-1");
        expect(captured[3].clientOperationId).toBe("gen:regen-2");
        expect(captured[2].retryOf).toBeUndefined();
    });

    test("resolveNodeRetryContext preserves clientOperationId across pre-ack retry failure while resetGenerationTaskMetadata clears it on regenerate", async () => {
        const firstRetry = await resolveNodeRetryContext({ taskId: "failed-task-2" });
        expect(firstRetry.clientOperationId).toMatch(/^retry:[0-9a-f]{64}$/);
        expect(firstRetry.retryOf).toBe("failed-task-2");
        expect(firstRetry.attemptGroupId).toBe("failed-task-2");

        // Simulates pre-ack network failure after resetGenerationTaskMetadata cleared taskId but retryContext fields were stamped.
        const secondRetryAfterPreAckFailure = await resolveNodeRetryContext({
            retryOf: firstRetry.retryOf,
            attemptGroupId: firstRetry.attemptGroupId,
            taskClientOperationId: firstRetry.clientOperationId,
        });
        expect(secondRetryAfterPreAckFailure).toEqual(firstRetry);

        // Regenerate resets task metadata and produces empty retryContext so a fresh gen:<uuid> is allocated.
        const reset = resetGenerationTaskMetadata(
            {
                taskId: "failed-task-2",
                retryOf: firstRetry.retryOf,
                attemptGroupId: firstRetry.attemptGroupId,
                taskClientOperationId: firstRetry.clientOperationId,
            },
            "loading",
        );
        expect(await resolveNodeRetryContext(reset)).toEqual({});
    });

    test("emits explicit routeKind and omits client protocol fields on system channels", async () => {
        const logicalPrepared = await prepareBackendGenerationTask({ mode: "image", prompt: "hello", config: logicalImageConfig() });
        expect(logicalPrepared.routeKind).toBe("logical_model");

        const systemConfig: AiConfig = {
            ...defaultConfig,
            model: "sys-image-1",
            imageModel: "sys-image-1",
            channels: [
                {
                    id: "sys-ch-1",
                    name: "system",
                    scope: "system",
                    apiFormat: "openai",
                    interfaceType: "openai-image",
                    baseUrl: "https://internal.invalid/v1",
                    apiKey: "should-not-send",
                    model: "sys-image-1",
                    models: ["sys-image-1"],
                },
            ],
        };
        const systemPrepared = await prepareBackendGenerationTask({ mode: "image", prompt: "hello", config: systemConfig });
        expect(systemPrepared.routeKind).toBe("system_channel");
        const cfg = (systemPrepared.input?.config as Record<string, unknown>) ?? {};
        expect(cfg.channelId).toBe("sys-ch-1");
        expect(cfg.model).toBe("sys-image-1");
        expect(cfg.capabilityConfig).toBeUndefined();
        expect(cfg.interfaceType).toBeUndefined();
        expect(cfg.apiFormat).toBeUndefined();
        expect(cfg.baseUrl).toBeUndefined();
        expect(cfg.apiKey).toBeUndefined();

        const customConfig: AiConfig = {
            ...defaultConfig,
            model: "custom-image-1",
            imageModel: "custom-image-1",
            channels: [
                {
                    id: "",
                    name: "custom",
                    apiFormat: "openai",
                    interfaceType: "openai-image",
                    baseUrl: "https://custom.example.com/v1",
                    apiKey: "user-key",
                    model: "custom-image-1",
                    models: ["custom-image-1"],
                },
            ],
        };
        const customPrepared = await prepareBackendGenerationTask({ mode: "image", prompt: "hello", config: customConfig });
        expect(customPrepared.routeKind).toBe("custom_channel");
    });
});
