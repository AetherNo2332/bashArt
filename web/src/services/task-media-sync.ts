import { parseMediaDescriptor, type MediaDescriptor } from "@/lib/media-descriptor";
import { StaleSessionScopeError } from "@/lib/session-scope";
import { getActiveSessionScope, getActiveUserScope } from "@/lib/user-scope";
import { ApiError, http, type BackendEnvelope } from "@/services/api/request";
import { getCachedResourceBlob, isDirectMediaStorageKey } from "@/services/resource-blob-cache";
import { DirectTaskMediaCleanedError, resolveDirectTaskMedia } from "@/services/task-media-delivery";

export type MediaSyncTarget = { scope: "project" | "canvas" | "resource"; id: string };
export type TaskMediaSyncOutput = { id: string; index: number; descriptor: MediaDescriptor };
export type MediaSyncRule = MediaSyncTarget & { enabled?: boolean | null };
export type TaskMediaPreview = { status: "ready"; url: string } | { status: "cleaned" | "unavailable" };
export type TaskMediaSyncOutputState = TaskMediaSyncOutput & {
    // undefined means a failed read. null means the lookup succeeded and found nothing.
    mirror?: MediaDescriptor | null;
    localBytes?: number | null;
    preview?: TaskMediaPreview;
};
export type TaskMediaSyncSnapshot = { rules: MediaSyncRule[]; outputs: TaskMediaSyncOutputState[] };
export type TaskMediaUploadResult = "uploaded" | "missing" | "failed";

function directStorageKey(id: string) {
    const key = `direct-media:${id}`;
    if (!isDirectMediaStorageKey(key)) throw new Error("Invalid task media ID");
    return key;
}

export function taskMediaSyncOutputs(resultJson?: string): TaskMediaSyncOutput[] {
    if (!resultJson) return [];
    let images: unknown;
    try {
        images = JSON.parse(resultJson)?.images;
    } catch {
        return [];
    }
    if (!Array.isArray(images)) return [];
    const seen = new Set<string>();
    return images.flatMap((image, index) => {
        try {
            const descriptor = parseMediaDescriptor(image?.mediaDescriptor);
            const { origin, resourceId } = descriptor;
            if (origin === "cleaned") return [{ id: `cleaned:${index}`, index, descriptor }];
            if (origin !== "direct" || !resourceId || seen.has(resourceId)) return [];
            directStorageKey(resourceId);
            seen.add(resourceId);
            return [{ id: resourceId, index, descriptor }];
        } catch {
            return [];
        }
    });
}

export function taskMediaSyncTargets(outputs: TaskMediaSyncOutput[], canvasId?: string, projectId?: string): MediaSyncTarget[] {
    const targets: MediaSyncTarget[] = [];
    // 顶层画布的过渡 DTO 把画布 ID 同时写入 projectId 与 canvasId。
    if (projectId && projectId !== canvasId) targets.push({ scope: "project", id: projectId });
    if (canvasId) targets.push({ scope: "canvas", id: canvasId });
    return targets.concat(outputs.filter(({ descriptor }) => descriptor.origin === "direct").map(({ id }) => ({ scope: "resource", id })));
}

export function taskMediaSyncEnabled(rules: MediaSyncRule[], outputId: string): boolean | undefined {
    const resource = rules.find((rule) => rule.scope === "resource" && rule.id === outputId);
    const canvas = rules.find((rule) => rule.scope === "canvas");
    const project = rules.find((rule) => rule.scope === "project");
    for (const rule of [resource, canvas, project]) {
        if (rule && rule.enabled !== null) return rule.enabled;
    }
    return false;
}

export function taskMediaSyncCandidates(snapshot: TaskMediaSyncSnapshot, target?: MediaSyncTarget) {
    return snapshot.outputs.filter((output) => {
        if (target?.scope === "resource" && output.id !== target.id) return false;
        return output.preview?.status !== "cleaned" && output.mirror === null && taskMediaSyncEnabled(snapshot.rules, output.id) === true;
    });
}

export function estimateTaskMediaSyncBytes(outputs: TaskMediaSyncOutputState[]) {
    let bytes = 0;
    let partial = false;
    for (const { mirror, localBytes, preview } of outputs) {
        if (preview?.status === "cleaned") continue;
        if (mirror === undefined || (mirror === null && localBytes === undefined)) partial = true;
        if (mirror === null && localBytes) bytes += localBytes;
    }
    return { bytes, partial };
}

type MediaSyncDependencies = {
    transport: Pick<typeof http, "get" | "put" | "post" | "raw">;
    readBlob: typeof getCachedResourceBlob;
    getUserScope: typeof getActiveUserScope;
    getSessionScope: typeof getActiveSessionScope;
    resolveDirect: typeof resolveDirectTaskMedia;
};

type BackfillItem = { taskId: string; outputId: string; bytes: number };

const defaultDependencies: MediaSyncDependencies = {
    transport: http,
    readBlob: getCachedResourceBlob,
    getUserScope: getActiveUserScope,
    getSessionScope: getActiveSessionScope,
    resolveDirect: resolveDirectTaskMedia,
};

export function createTaskMediaSyncClient(taskId: string, signal: AbortSignal, deps = defaultDependencies) {
    const owner = deps.getUserScope();
    const session = deps.getSessionScope();
    const assertCurrent = () => {
        signal.throwIfAborted();
        if (owner === "guest" || deps.getUserScope() !== owner || deps.getSessionScope() !== session || (session && session.userId !== owner)) {
            throw new StaleSessionScopeError();
        }
    };
    const taskPath = `/tasks/${pathSegment(taskId)}`;
    const rulePath = ({ scope, id }: MediaSyncTarget) => `${taskPath}/media-sync/${scope}/${pathSegment(id)}`;
    const mirrorPath = (outputId: string, sourceTaskId = taskId) => `/tasks/${pathSegment(sourceTaskId)}/media/${pathSegment(outputId)}/mirror`;

    async function current<T>(run: () => Promise<T>) {
        assertCurrent();
        try {
            const value = await run();
            assertCurrent();
            return value;
        } catch (error) {
            assertCurrent();
            throw error;
        }
    }

    async function readOrUnknown<T>(run: () => Promise<T>) {
        try {
            return await current(run);
        } catch {
            assertCurrent();
            return undefined;
        }
    }

    const readBlob = (outputId: string) => current(() => deps.readBlob(directStorageKey(outputId)));
    const readRule = (target: MediaSyncTarget) =>
        current(async () => {
            const { enabled } = await deps.transport.get<{ enabled: unknown }>(rulePath(target), { signal });
            if (enabled !== null && typeof enabled !== "boolean") throw new Error("Invalid task media sync rule");
            return enabled;
        });
    const readMirror = (outputId: string) =>
        current(async () => {
            try {
                const { mediaDescriptor } = await deps.transport.get<{ mediaDescriptor?: unknown }>(mirrorPath(outputId), { signal });
                if (mediaDescriptor === undefined) return null;
                const descriptor = parseMediaDescriptor(mediaDescriptor);
                return descriptor.origin === "cleaned" ? descriptor : storedMirror(descriptor);
            } catch (error) {
                if (error instanceof ApiError && (error.status === 410 || error.code === 410)) return { origin: "cleaned" } as const;
                throw error;
            }
        });

    async function preview(output: TaskMediaSyncOutput, mirror?: MediaDescriptor | null): Promise<TaskMediaPreview> {
        assertCurrent();
        if (output.descriptor.origin === "cleaned" || mirror?.origin === "cleaned") return { status: "cleaned" };
        try {
            const resolved = await current(() => deps.resolveDirect(taskId, output.descriptor, signal, mirror));
            return { status: "ready", url: resolved.objectUrl };
        } catch (error) {
            assertCurrent();
            return { status: error instanceof DirectTaskMediaCleanedError ? "cleaned" : "unavailable" };
        }
    }

    async function readOutput(output: TaskMediaSyncOutput, knownMirror?: MediaDescriptor | null): Promise<TaskMediaSyncOutputState> {
        if (output.descriptor.origin === "cleaned") return { ...output, mirror: null, localBytes: null, preview: { status: "cleaned" } };
        const mirror = knownMirror === undefined ? await readOrUnknown(() => readMirror(output.id)) : knownMirror;
        const resolved = await preview(output, mirror);
        // The direct resolver may have just populated this device's cache while opening the preview.
        const localBytes = resolved.status === "cleaned" ? null : await readOrUnknown(async () => (await readBlob(output.id))?.size || null);
        return { ...output, mirror, localBytes, preview: resolved };
    }

    async function upload(outputId: string, sourceTaskId = taskId) {
        const blob = await readBlob(outputId);
        if (!blob?.size) return null;
        const form = new FormData();
        form.append("file", blob, outputId);
        return current(async () => {
            const { mediaDescriptor } = await deps.transport.post<{ mediaDescriptor: unknown }>(mirrorPath(outputId, sourceTaskId), form, { signal });
            return storedMirror(mediaDescriptor);
        });
    }

    return {
        assertCurrent,
        readOutput,
        async readTargets(outputs: TaskMediaSyncOutput[]) {
            const scopes = await current(() => deps.transport.get<{ projectId?: string; canvasId?: string }>(`${taskPath}/media-sync`, { signal }));
            return taskMediaSyncTargets(outputs, scopes.canvasId, scopes.projectId);
        },
        async read(targets: MediaSyncTarget[], outputs: TaskMediaSyncOutput[]): Promise<TaskMediaSyncSnapshot> {
            const [rules, outputStates] = await Promise.all([Promise.all(targets.map(async (target) => ({ ...target, enabled: await readOrUnknown(() => readRule(target)) }))), Promise.all(outputs.map((output) => readOutput(output)))]);
            assertCurrent();
            return { rules, outputs: outputStates };
        },
        setRule: (target: MediaSyncTarget, enabled: boolean) => current(() => deps.transport.put<unknown>(rulePath(target), { enabled }, { signal })),
        upload,
        async prepareBackfill(target: MediaSyncTarget) {
            const ready: BackfillItem[] = [];
            let after: string | undefined;
            do {
                const page: { items: Omit<BackfillItem, "bytes">[]; nextCursor?: string } = await current(() => deps.transport.get(`${rulePath(target)}/backfill`, { params: { after }, signal }));
                for (const item of page.items) {
                    const blob = await readBlob(item.outputId);
                    if (blob?.size) ready.push({ ...item, bytes: blob.size });
                }
                after = page.nextCursor;
            } while (after);
            return { items: ready, bytes: ready.reduce((sum, item) => sum + item.bytes, 0) };
        },
        async backfill(items: BackfillItem[]) {
            let uploaded = 0;
            const failed: BackfillItem[] = [];
            for (const item of items) {
                try {
                    if (await upload(item.outputId, item.taskId)) uploaded += 1;
                    else failed.push(item);
                } catch {
                    assertCurrent();
                    failed.push(item);
                }
            }
            return { uploaded, failed };
        },
        remove: (outputId: string) =>
            current(async () => {
                // The delete contract allows an empty body. The Gin handler currently sends an empty success envelope.
                const { status, data } = await deps.transport.raw<BackendEnvelope<unknown> | "">({ method: "delete", url: mirrorPath(outputId), signal });
                if (status === 204 || data === "" || data?.code === 0) return;
                throw new ApiError(data?.msg || "删除云端副本失败", { status, code: data?.code, reason: data?.reason });
            }),
    };
}

export type TaskMediaSyncClient = ReturnType<typeof createTaskMediaSyncClient>;

export async function uploadTaskMediaCandidates(
    client: Pick<TaskMediaSyncClient, "upload" | "assertCurrent">,
    candidates: TaskMediaSyncOutputState[],
    onResult: (output: TaskMediaSyncOutputState, result: TaskMediaUploadResult, mirror?: MediaDescriptor, error?: unknown) => void | Promise<void>,
) {
    for (const output of candidates) {
        let mirror: MediaDescriptor | null;
        try {
            mirror = await client.upload(output.id);
        } catch (error) {
            client.assertCurrent();
            await onResult(output, "failed", undefined, error);
            continue;
        }
        client.assertCurrent();
        await onResult(output, mirror ? "uploaded" : "missing", mirror ?? undefined);
    }
}

function pathSegment(id: string) {
    if (!id.trim() || id === "." || id === "..") throw new Error("Invalid task media sync identity");
    return encodeURIComponent(id);
}

function storedMirror(value: unknown) {
    const descriptor = parseMediaDescriptor(value);
    if (descriptor.origin !== "store" || !descriptor.resourceId || descriptor.sealed) throw new Error("Invalid task media mirror");
    return descriptor;
}

export function taskMediaSyncError(error: unknown, fallback: string) {
    return error instanceof ApiError ? error.message || fallback : fallback;
}
