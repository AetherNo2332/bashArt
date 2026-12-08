import assert from "node:assert/strict";
import { Buffer } from "node:buffer";
import test from "node:test";

import { importMediaDescriptorKey, type MediaDescriptor } from "@/lib/media-descriptor";
import { StaleSessionScopeError } from "@/lib/session-scope";
import { ApiError } from "@/services/api/request";
import { createDirectTaskMediaResolver, DirectTaskMediaCleanedError } from "./task-media-delivery";

const upstream = "https://media.example/image.png?token=private";
const resourceId = "generation_test";
const storageKey = `direct-media:${resourceId}`;
const objectUrl = "blob:https://app.example/local-media";
const rawKey = new Uint8Array(32).fill(255);
const encodedKey = Buffer.from(rawKey).toString("base64url");
const png = Uint8Array.from(Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aNWQAAAAASUVORK5CYII=", "base64"));

async function directDescriptor(expiresAt = Date.now() + 60_000): Promise<MediaDescriptor> {
    const key = await crypto.subtle.importKey("raw", rawKey, "AES-GCM", false, ["encrypt"]);
    const iv = crypto.getRandomValues(new Uint8Array(12));
    const encoder = new TextEncoder();
    const plaintext = encoder.encode(JSON.stringify({ url: upstream, expiresAt, nonce: "AA" }));
    const ciphertext = await crypto.subtle.encrypt({ name: "AES-GCM", iv, additionalData: encoder.encode("bashart:media-descriptor:v1") }, key, plaintext);
    return {
        origin: "direct",
        resourceId,
        mimeType: "image/png",
        sizeBytes: png.byteLength,
        sealed: { iv: Buffer.from(iv).toString("base64url"), ciphertext: Buffer.from(ciphertext).toString("base64url") },
    };
}

type ResolverDeps = Parameters<typeof createDirectTaskMediaResolver>[0];

function resolver(overrides: Partial<ResolverDeps> = {}) {
    const scope = { userId: "owner-a", generation: 1 };
    return createDirectTaskMediaResolver({
        getSessionScope: () => scope,
        getUserScope: () => scope.userId,
        getKey: async () => assert.fail("Unexpected key request"),
        fetchMedia: async () => assert.fail("Unexpected upstream request"),
        readCachedUrl: async () => "",
        primeCache: async () => assert.fail("Unexpected cache write"),
        ...overrides,
    });
}

test("imports only an unpadded AES-256-GCM decrypt key and makes it non-extractable", async () => {
    const key = await importMediaDescriptorKey(encodedKey);
    assert.equal(key.extractable, false);
    assert.deepEqual(key.usages, ["decrypt"]);
    assert.deepEqual(key.algorithm, { name: "AES-GCM", length: 256 });
    for (const invalid of [undefined, `${encodedKey}=`, encodedKey.replace(/_/g, "/"), `${encodedKey.slice(0, -1)}9`, Buffer.alloc(16).toString("base64url")]) {
        await assert.rejects(importMediaDescriptorKey(invalid), /Invalid media descriptor key/);
    }
});

test("returns a cached object URL before requesting a key, even for an expired sealed payload", async () => {
    const resolve = resolver({
        readCachedUrl: async (key) => {
            assert.equal(key, storageKey);
            return objectUrl;
        },
    });
    assert.deepEqual(await resolve("task-a", await directDescriptor(Date.now() - 1000)), { storageKey, objectUrl });
});

test("uses a cloud mirror on a cold browser and rejects a tombstone before reading stale local bytes", async () => {
    const descriptor = await directDescriptor();
    const mirror = resolver({
        readState: async (id, task) => {
            assert.equal(id, resourceId);
            assert.equal(task, "task-a");
            return { descriptor: { origin: "store", resourceId: "mirror-a" }, localOnly: false };
        },
        readCachedUrl: async () => assert.fail("Mirror is authoritative"),
    });
    assert.equal((await mirror("task-a", descriptor)).storageKey, "resource:mirror-a");
    const cleaned = resolver({
        readState: async () => ({ descriptor: { origin: "cleaned" }, localOnly: false }),
        readCachedUrl: async () => assert.fail("Tombstone blocks cached bytes"),
    });
    await assert.rejects(cleaned("task-a", descriptor), DirectTaskMediaCleanedError);
    const localOnly = resolver({ readState: async () => ({ descriptor: undefined, localOnly: true }) });
    await assert.rejects(localOnly("task-a", descriptor), DirectTaskMediaCleanedError);
});

test("decrypts a cache miss, makes a credentialless request and caches only the validated Blob", async () => {
    const signal = new AbortController().signal;
    const steps: string[] = [];
    const resolve = resolver({
        readCachedUrl: async (key) => {
            steps.push("cache");
            assert.equal(key, storageKey);
            return "";
        },
        getKey: async (path, config) => {
            steps.push("key");
            assert.equal(path, `/tasks/task%3Fone/media/${resourceId}/key`);
            assert.equal(config.signal, signal);
            return { key: encodedKey };
        },
        fetchMedia: async (url, init) => {
            steps.push("fetch");
            assert.equal(url, upstream);
            assert.deepEqual(init, { mode: "cors", credentials: "omit", redirect: "error", referrerPolicy: "no-referrer", cache: "no-store", signal });
            return new Response(png, { headers: { "Content-Type": "Image/PNG; charset=binary" } });
        },
        primeCache: async (key, blob) => {
            steps.push("prime");
            assert.equal(key, storageKey);
            assert.equal(blob.type, "image/png");
            assert.deepEqual(new Uint8Array(await blob.arrayBuffer()), png);
            return objectUrl;
        },
    });
    assert.deepEqual(await resolve("task?one", await directDescriptor(), signal), { storageKey, objectUrl });
    assert.deepEqual(steps, ["cache", "key", "fetch", "prime"]);
});

test("does not fetch upstream for expired or unauthenticated payloads", async () => {
    const expired = await directDescriptor(Date.now() - 1000);
    const resolve = resolver({ getKey: async () => ({ key: encodedKey }) });
    await assert.rejects(resolve("task-a", expired), /expired/);

    const wrongKey = resolver({ getKey: async () => ({ key: Buffer.alloc(32).toString("base64url") }) });
    await assert.rejects(wrongKey("task-a", await directDescriptor()), { name: "OperationError" });
});

test("distinguishes explicit HTTP 410 from a retryable failure", async () => {
    const descriptor = await directDescriptor();
    const resolveKeyGone = resolver({
        getKey: async () => {
            throw new ApiError("Gone", { status: 410 });
        },
    });
    await assert.rejects(resolveKeyGone("task-a", descriptor), DirectTaskMediaCleanedError);

    for (const status of [410, 503]) {
        const resolve = resolver({ getKey: async () => ({ key: encodedKey }), fetchMedia: async () => new Response(null, { status }) });
        await assert.rejects(resolve("task-a", descriptor), (error: unknown) => (status === 410 ? error instanceof DirectTaskMediaCleanedError : error instanceof ApiError && error.status === 503 && error.retryable));
    }

    const resolveNetworkError = resolver({
        getKey: async () => ({ key: encodedKey }),
        fetchMedia: async () => {
            throw new TypeError(`Could not reach ${upstream}`);
        },
    });
    await assert.rejects(resolveNetworkError("task-a", descriptor), (error: unknown) => error instanceof ApiError && error.retryable && !error.message.includes(upstream) && error.cause === undefined);
});

test("rejects invalid media type, size and partial delivery before priming", async () => {
    const descriptor = await directDescriptor();
    for (const [response, expected] of [
        [new Response("<html>error</html>", { headers: { "Content-Type": "text/html" } }), /content type/],
        [new Response("<svg/>", { headers: { "Content-Type": "image/svg+xml" } }), /content type/],
        [new Response(png, { headers: { "Content-Type": "image/jpeg" } }), /content type/],
        [new Response(png, { status: 206, headers: { "Content-Type": "image/png" } }), /partial response/],
        [new Response(null, { headers: { "Content-Type": "image/png" } }), /size/],
        [new Response(png.slice(0, 12), { headers: { "Content-Type": "image/png" } }), /size/],
    ] as const) {
        const resolve = resolver({ getKey: async () => ({ key: encodedKey }), fetchMedia: async () => response });
        await assert.rejects(resolve("task-a", descriptor), expected);
    }
});

test("cancellation and a new session discard late direct media", async () => {
    const descriptor = await directDescriptor();
    const controller = new AbortController();
    const resolveAborted = resolver({
        getKey: async () => ({ key: encodedKey }),
        fetchMedia: async () => {
            controller.abort();
            return new Response(png, { headers: { "Content-Type": "image/png" } });
        },
    });
    await assert.rejects(resolveAborted("task-a", descriptor, controller.signal), { name: "AbortError" });

    let scope = { userId: "owner-a", generation: 1 };
    const resolveStale = resolver({
        getSessionScope: () => scope,
        getKey: async () => ({ key: encodedKey }),
        fetchMedia: async () => {
            scope = { ...scope, generation: 2 };
            return new Response(png, { headers: { "Content-Type": "image/png" } });
        },
    });
    await assert.rejects(resolveStale("task-a", descriptor), StaleSessionScopeError);
});
