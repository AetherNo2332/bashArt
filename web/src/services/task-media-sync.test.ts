import assert from "node:assert/strict";
import test from "node:test";

import { ApiError } from "@/services/api/request";
import { resourceFileUrl } from "@/services/api/resources";
import { createDirectTaskMediaResolver, DirectTaskMediaCleanedError } from "./task-media-delivery";
import { createTaskMediaSyncClient, estimateTaskMediaSyncBytes, taskMediaSyncCandidates, taskMediaSyncEnabled, taskMediaSyncOutputs, taskMediaSyncTargets, uploadTaskMediaCandidates, type TaskMediaSyncSnapshot } from "./task-media-sync";

type Dependencies = NonNullable<Parameters<typeof createTaskMediaSyncClient>[2]>;
const taskId = "task ü";
const target = { scope: "resource", id: "image-a" } as const;
const output = { id: target.id, index: 1, descriptor: { origin: "direct", resourceId: target.id } } as const;
const mirror = { origin: "store", resourceId: "cloud-a", sizeBytes: 3 } as const;
const localPreview = { status: "ready", url: "blob:local" } as const;

function setup(transport: Partial<Dependencies["transport"]> = {}, overrides: Partial<Omit<Dependencies, "transport">> = {}) {
    const controller = new AbortController();
    const session = { userId: "owner", generation: 1 };
    const client = createTaskMediaSyncClient(taskId, controller.signal, {
        getUserScope: () => "owner",
        getSessionScope: () => session,
        readBlob: async () => null,
        resolveDirect: async () => ({ storageKey: "direct-media:image-a", objectUrl: localPreview.url }),
        ...overrides,
        transport: {
            get: async () => assert.fail("Unexpected GET"),
            put: async () => assert.fail("Unexpected PUT"),
            post: async () => assert.fail("Unexpected POST"),
            raw: async () => assert.fail("Unexpected raw request"),
            ...transport,
        },
    });
    return { client, controller };
}

test("reads distinct direct image outputs and preserves cleaned tombstones and result order", () => {
    const image = (resourceId: string, origin = "direct") => ({ mediaDescriptor: { origin, resourceId } });
    const cleaned = { id: "cleaned:4", index: 4, descriptor: { origin: "cleaned", resourceId: "cleaned" } } as const;
    assert.deepEqual(
        taskMediaSyncOutputs(
            JSON.stringify({
                images: [image("old", "store"), image("image-a"), image("image-a"), image("../path"), image("cleaned", "cleaned")],
                video: image("not-an-image"),
            }),
        ),
        [output, cleaned],
    );
    assert.deepEqual(taskMediaSyncOutputs("{invalid"), []);
    assert.deepEqual(taskMediaSyncTargets([output, cleaned], "canvas-a", "project-a"), [{ scope: "project", id: "project-a" }, { scope: "canvas", id: "canvas-a" }, target]);
    assert.deepEqual(taskMediaSyncTargets([output], "canvas-a", "canvas-a"), [{ scope: "canvas", id: "canvas-a" }, target]);
});

test("resolves project and canvas scopes from server facts", async () => {
    const { client } = setup({
        get: async <T>(path: string) => {
            assert.equal(path, "/tasks/task%20%C3%BC/media-sync");
            return { projectId: "project-a", canvasId: "canvas-a" } as T;
        },
    });
    assert.deepEqual(await client.readTargets([output]), [{ scope: "project", id: "project-a" }, { scope: "canvas", id: "canvas-a" }, target]);
});

test("a specific explicit off overrides an inherited on and an unknown rule blocks upload", () => {
    const snapshot: TaskMediaSyncSnapshot = {
        rules: [
            { scope: "project", id: "project-a", enabled: true },
            { scope: "canvas", id: "canvas-a", enabled: null },
            { ...target, enabled: false },
            { scope: "resource", id: "image-b", enabled: null },
            { scope: "resource", id: "image-c" },
        ],
        outputs: [
            { ...output, mirror: null, localBytes: 12 },
            { ...output, id: "image-b", index: 2, mirror: null, localBytes: 17 },
            { ...output, id: "image-c", index: 3, mirror: null, localBytes: 2 },
            { ...output, id: "image-d", index: 4, mirror, localBytes: 3 },
            { ...output, id: "image-e", index: 5, localBytes: 99 },
        ],
    };
    assert.equal(taskMediaSyncEnabled(snapshot.rules, "image-a"), false);
    assert.equal(taskMediaSyncEnabled(snapshot.rules, "image-b"), true);
    assert.equal(taskMediaSyncEnabled(snapshot.rules, "image-c"), undefined);
    assert.equal(taskMediaSyncEnabled([{ ...target, enabled: null }], target.id), false);
    assert.deepEqual(
        taskMediaSyncCandidates(snapshot).map(({ id }) => id),
        ["image-b"],
    );
    assert.deepEqual(taskMediaSyncCandidates(snapshot, target), []);
    assert.deepEqual(estimateTaskMediaSyncBytes(snapshot.outputs), { bytes: 31, partial: true });
});

test("reads rules and mirrors and sends an explicit off without deleting a mirror", async () => {
    const calls: unknown[][] = [];
    const { client, controller } = setup(
        {
            get: async <T>(path: string) => {
                calls.push(["GET", path]);
                return (path.endsWith("/mirror") ? { mediaDescriptor: mirror } : { enabled: null }) as T;
            },
            put: async <T>(path: string, data: unknown, config?: { signal?: unknown }) => {
                calls.push(["PUT", path, data, config?.signal]);
                return undefined as T;
            },
        },
        {
            readBlob: async (key) => {
                assert.equal(key, "direct-media:image-a");
                return new Blob(["png"], { type: "image/png" });
            },
        },
    );
    assert.deepEqual(await client.read([target], [output]), {
        rules: [{ ...target, enabled: null }],
        outputs: [{ ...output, mirror, localBytes: 3, preview: localPreview }],
    });
    await client.setRule(target, false);
    assert.deepEqual(calls, [
        ["GET", "/tasks/task%20%C3%BC/media-sync/resource/image-a"],
        ["GET", "/tasks/task%20%C3%BC/media/image-a/mirror"],
        ["PUT", "/tasks/task%20%C3%BC/media-sync/resource/image-a", { enabled: false }, controller.signal],
    ]);
});

test("uploads a cached Blob with the multipart file field and skips missing bytes", async () => {
    let writes = 0;
    const { client } = setup(
        {
            post: async <T>(path: string, data: unknown) => {
                writes += 1;
                assert.equal(path, "/tasks/task%20%C3%BC/media/image-a/mirror");
                assert.ok(data instanceof FormData);
                const file = data.get("file");
                assert.ok(file instanceof Blob);
                assert.equal(file.type, "image/png");
                assert.equal(await file.text(), "png");
                return { mediaDescriptor: mirror } as T;
            },
        },
        { readBlob: async (key) => (key === "direct-media:image-a" ? new Blob(["png"], { type: "image/png" }) : null) },
    );
    assert.deepEqual(await client.upload(output.id), mirror);
    assert.equal(await client.upload("missing"), null);
    assert.equal(writes, 1);
});

test("marks read failures as unknown while retaining a successful scope or mirror lookup", async () => {
    const { client } = setup(
        {
            get: async <T>(path: string) => {
                if (path.endsWith("/mirror")) return {} as T;
                throw new ApiError("Rule read failed", { status: 500 });
            },
        },
        {
            readBlob: async () => {
                throw new Error("IndexedDB unavailable");
            },
        },
    );
    const snapshot = await client.read([target], [output]);
    assert.deepEqual(snapshot, {
        rules: [{ ...target, enabled: undefined }],
        outputs: [{ ...output, mirror: null, localBytes: undefined, preview: localPreview }],
    });
    assert.deepEqual(taskMediaSyncCandidates(snapshot), []);
});

test("explicit delete accepts an empty body and preserves an envelope failure", async () => {
    let data: unknown = "";
    const { client } = setup({
        raw: async <T>(config: Parameters<Dependencies["transport"]["raw"]>[0]) => {
            assert.equal(config.method, "delete");
            assert.equal(config.url, "/tasks/task%20%C3%BC/media/image-a/mirror");
            return { data, status: data === "" ? 204 : 200 } as Awaited<ReturnType<Dependencies["transport"]["raw"]>> & { data: T };
        },
    });
    await client.remove(output.id);
    data = { code: 0, data: {} };
    await client.remove(output.id);
    data = { code: 403, msg: "Forbidden" };
    await assert.rejects(client.remove(output.id), { code: 403 });
});

test("an account change during the cache read prevents sending the previous account's bytes", async () => {
    let generation = 1;
    let session = { userId: "owner", generation };
    const { client } = setup(
        {},
        {
            getSessionScope: () => session,
            readBlob: async () => {
                session = { userId: "owner", generation: ++generation };
                return new Blob(["png"], { type: "image/png" });
            },
        },
    );
    await assert.rejects(client.upload(output.id), { name: "StaleSessionScopeError" });
});

test("partial upload results are reported individually and cancellation stops subsequent outputs", async () => {
    const ids = ["failed", "missing", "uploaded", "cancelled", "must-not-start"];
    const results: unknown[][] = [];
    const started: string[] = [];
    const controller = new AbortController();
    const client = {
        assertCurrent: () => controller.signal.throwIfAborted(),
        upload: async (id: string) => {
            started.push(id);
            if (id === "failed") throw new ApiError("quota", { status: 403 });
            if (id === "missing") return null;
            if (id === "cancelled") controller.abort();
            return mirror;
        },
    };
    await assert.rejects(
        uploadTaskMediaCandidates(
            client,
            ids.map((id, index) => ({ ...output, id, index })),
            ({ id }, state) => {
                results.push([id, state]);
            },
        ),
        { name: "AbortError" },
    );
    assert.deepEqual(results, [
        ["failed", "failed"],
        ["missing", "missing"],
        ["uploaded", "uploaded"],
    ]);
    assert.deepEqual(started, ids.slice(0, 4));
});

test("a cold device previews the returned cloud mirror, and confirmed deletion falls back to the original cache", async () => {
    let cachedUrl = "";
    let cacheReads = 0;
    const resolveDirect = createDirectTaskMediaResolver({
        getUserScope: () => "owner",
        getSessionScope: () => null,
        getKey: async () => assert.fail("Do not request an upstream key"),
        fetchMedia: async () => assert.fail("Do not fetch upstream"),
        readCachedUrl: async () => {
            cacheReads += 1;
            return cachedUrl;
        },
        primeCache: async () => assert.fail("Do not store mirror bytes as the direct original"),
    });
    const { client } = setup({ get: async <T>() => ({ mediaDescriptor: mirror }) as T }, { resolveDirect });
    assert.deepEqual((await client.readOutput(output)).preview, { status: "ready", url: resourceFileUrl(mirror.resourceId) });
    assert.equal(cacheReads, 0);
    cachedUrl = localPreview.url;
    assert.deepEqual((await client.readOutput(output, null)).preview, localPreview);
    assert.equal(cacheReads, 1);
    assert.deepEqual((await client.readOutput(output, mirror)).preview, { status: "ready", url: resourceFileUrl(mirror.resourceId) });
});

test("tombstones from the task result, mirror lookup, or direct resolver prevent preview and re-upload", async () => {
    const tombstone = { origin: "cleaned" } as const;
    const { client } = setup(
        {
            get: async () => {
                throw new ApiError("Gone", { status: 410 });
            },
        },
        {
            resolveDirect: async () => {
                throw new DirectTaskMediaCleanedError();
            },
        },
    );
    const cleaned = { status: "cleaned" };
    assert.deepEqual((await client.readOutput({ ...output, descriptor: tombstone })).preview, cleaned);
    assert.deepEqual((await client.readOutput(output)).preview, cleaned);
    const directGone = await client.readOutput(output, null);
    assert.deepEqual(directGone.preview, cleaned);
    assert.deepEqual(taskMediaSyncCandidates({ rules: [{ ...target, enabled: true }], outputs: [directGone] }), []);
});
