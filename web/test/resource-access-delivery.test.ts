import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import localforage from "localforage";

import { applyGenerationTaskResultToNodes } from "@/lib/canvas/canvas-generation-task-sync";
import { generationErrorMessage, isResourceDeliveryFailureTerminal } from "@/lib/generation-error";
import { setActiveUserScope } from "@/lib/user-scope";
import { apiClient } from "@/services/api/request";
import { clearResourceAccessCache, getResourceAccess, invalidateResourceAccess } from "@/services/api/resources";
import type { GenerationTask } from "@/services/api/task-center";
import { resolveMediaUrl } from "@/services/file-storage";
import { resolveImageUrl } from "@/services/image-storage";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

const originalAdapter = apiClient.defaults.adapter;
const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
const originalGetItem = localforage.getItem;
const originalSetItem = localforage.setItem;
const originalRemoveItem = localforage.removeItem;

const scope = "resource-access-owner";
const resourceId = "8f14e45fceea167a5a36dedd4bea2543";
const storageKey = `resource:${resourceId}`;
const persistedKey = (variant: "original" | "playback" | "thumbnail" = "original") => `resource-access-v1:${resourceId}:${variant}:user:${scope}`;

let storageValues = new Map<string, unknown>();
let accessRequests = 0;

function installStorage() {
    storageValues = new Map<string, unknown>();
    localforage.getItem = (async (key: string) => storageValues.get(key) ?? null) as typeof localforage.getItem;
    localforage.setItem = (async (key: string, value: unknown) => {
        storageValues.set(key, value);
        return value;
    }) as typeof localforage.setItem;
    localforage.removeItem = (async (key: string) => {
        storageValues.delete(key);
    }) as typeof localforage.removeItem;
    const localValues = new Map<string, string>();
    Object.defineProperty(globalThis, "window", {
        configurable: true,
        value: {
            localStorage: {
                getItem: (key: string) => localValues.get(key) ?? null,
                setItem: (key: string, value: string) => void localValues.set(key, value),
                removeItem: (key: string) => void localValues.delete(key),
            },
        },
    });
    setActiveUserScope(scope);
}

function accessResponse(url: string) {
    const expiresAt = new Date(Date.now() + 60 * 60_000).toISOString();
    return { code: 0, data: { items: [{ access: { resourceId, url, delivery: "cdn", issuedAt: new Date().toISOString(), expiresAt, refreshAt: expiresAt, revision: "rev-1" } }] } };
}

function serveAccessURLs(urls: string[]) {
    apiClient.defaults.adapter = async (config) => {
        const url = urls[Math.min(accessRequests, urls.length - 1)];
        accessRequests += 1;
        return { config, headers: {}, status: 200, statusText: "OK", data: accessResponse(url) };
    };
}

function serveAccessFailure(failure: { code?: number; reason?: string; msg?: string }) {
    apiClient.defaults.adapter = async (config) => {
        accessRequests += 1;
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { items: [{ error: failure }] } } };
    };
}

beforeEach(() => {
    installStorage();
    accessRequests = 0;
    clearResourceAccessCache();
});

afterEach(() => {
    apiClient.defaults.adapter = originalAdapter;
    clearResourceAccessCache();
    localforage.getItem = originalGetItem;
    localforage.setItem = originalSetItem;
    localforage.removeItem = originalRemoveItem;
    if (originalWindow) Object.defineProperty(globalThis, "window", originalWindow);
    else delete (globalThis as { window?: unknown }).window;
});

describe("资源访问错误保持结构化", () => {
    test("批量访问失败保留 status、code 与 reason，调用方不必解析文案", async () => {
        serveAccessFailure({ code: 503, reason: "resource_origin_private", msg: "对象存储源站不可由浏览器直连，请配置公网 OSS 源站或 CDN" });
        await expect(getResourceAccess(storageKey, "display")).rejects.toMatchObject({
            name: "ApiError",
            status: 503,
            code: 503,
            reason: "resource_origin_private",
            message: "对象存储源站不可由浏览器直连，请配置公网 OSS 源站或 CDN",
        });
        expect(accessRequests).toBe(1);
    });

    test("资源失效的错误码同样原样上抛", async () => {
        serveAccessFailure({ code: 410, reason: "resource_failed", msg: "资源已失效：本地兜底文件不存在" });
        await expect(getResourceAccess(storageKey, "display")).rejects.toMatchObject({ status: 410, reason: "resource_failed" });
    });
});

describe("资源访问缓存与重新获取", () => {
    test("展示地址命中持久缓存时不再请求后端", async () => {
        serveAccessURLs(["https://media.example.test/first.png", "https://media.example.test/second.png"]);
        expect(await getResourceAccess(storageKey, "display")).toMatchObject({ url: "https://media.example.test/first.png" });
        expect(storageValues.get(persistedKey())).toBeTruthy();
        clearResourceAccessCache();
        expect(await getResourceAccess(storageKey, "display")).toMatchObject({ url: "https://media.example.test/first.png" });
        expect(accessRequests).toBe(1);
    });

    test("forceRefresh 跳过 resource-access-v1 持久缓存并重新签发", async () => {
        serveAccessURLs(["https://media.example.test/first.png", "https://media.example.test/second.png"]);
        await getResourceAccess(storageKey, "display");
        clearResourceAccessCache();
        const refreshed = await getResourceAccess(storageKey, "display", "original", "", { forceRefresh: true });
        expect(refreshed.url).toBe("https://media.example.test/second.png");
        expect(accessRequests).toBe(2);
        // 新地址写回缓存，随后普通请求直接复用。
        expect(await getResourceAccess(storageKey, "display")).toMatchObject({ url: "https://media.example.test/second.png" });
        expect(accessRequests).toBe(2);
    });

    test("invalidateResourceAccess 清掉内存与持久缓存，重新获取一定回到后端", async () => {
        serveAccessURLs(["https://media.example.test/first.png", "https://media.example.test/second.png"]);
        await getResourceAccess(storageKey, "display");
        expect(storageValues.get(persistedKey())).toBeTruthy();
        await invalidateResourceAccess(storageKey);
        expect(storageValues.get(persistedKey())).toBeUndefined();
        // 内存缓存同样失效：不再需要先调用 clearResourceAccessCache。
        expect((await getResourceAccess(storageKey, "display")).url).toBe("https://media.example.test/second.png");
        expect(accessRequests).toBe(2);
    });

    test("resolveImageUrl 与 resolveMediaUrl 透传 forceRefresh", async () => {
        serveAccessURLs(["https://media.example.test/first.png", "https://media.example.test/second.png", "https://media.example.test/playback-first.mp4", "https://media.example.test/playback-second.mp4"]);
        await getResourceAccess(storageKey, "display");
        clearResourceAccessCache();
        expect(await resolveImageUrl(storageKey, "/stale.png", { forceRefresh: true })).toBe("https://media.example.test/second.png");
        expect(accessRequests).toBe(2);

        const playback = await resolveMediaUrl(storageKey, "/stale.mp4", "playback");
        clearResourceAccessCache();
        expect(await resolveMediaUrl(storageKey, "/stale.mp4", "playback", { forceRefresh: true })).not.toBe(playback);
        expect(accessRequests).toBe(4);
    });

    test("地址解析失败时不回退调用方传入的旧地址", async () => {
        serveAccessFailure({ code: 503, reason: "resource_cdn_unconfigured", msg: "CDN 访问鉴权未配置，请检查存储分发设置" });
        await expect(resolveImageUrl(storageKey, "/stale.png")).rejects.toMatchObject({ reason: "resource_cdn_unconfigured" });
    });

    test("applyGenerationTaskResultToNodes 在 forceRefresh 时绕过旧的持久签名缓存", async () => {
        serveAccessURLs(["https://media.example.test/stale-signed.png", "https://media.example.test/fresh-signed.png"]);
        await getResourceAccess(storageKey, "display");
        clearResourceAccessCache();

        const node: CanvasNodeData = {
            id: "image-node",
            title: "图片",
            type: CanvasNodeType.Image,
            position: { x: 0, y: 0 },
            width: 320,
            height: 320,
            metadata: { taskId: "task-1", status: "error", resourceReloadAvailable: true },
        };
        const task: GenerationTask = {
            id: "task-1",
            type: "canvas_image",
            status: "succeeded",
            prompt: "测试图",
            attempts: 1,
            createdAt: "",
            updatedAt: "",
            resultJson: JSON.stringify({ images: [{ storageKey, dataUrl: `/api/resources/${resourceId}/file`, width: 1024, height: 1024, bytes: 2048, mimeType: "image/png" }] }),
        };

        const applied = await applyGenerationTaskResultToNodes([node], task, node.id, { forceRefresh: true });
        expect(applied.updated).toBe(true);
        expect(applied.node?.metadata?.content).toBe("https://media.example.test/fresh-signed.png");
        expect(accessRequests).toBe(2);
    });
});

describe("资源交付失败的可自愈判定", () => {
    test("分发配置、资源失效/删除与鉴权失败是终态", () => {
        for (const reason of ["resource_origin_private", "resource_cdn_unconfigured", "resource_failed", "resource_deleted"]) {
            expect(isResourceDeliveryFailureTerminal({ reason })).toBe(true);
        }
        for (const status of [401, 403, 404, 410]) {
            expect(isResourceDeliveryFailureTerminal({ status })).toBe(true);
        }
    });

    test("瞬时失败与上传中仍可重新获取", () => {
        expect(isResourceDeliveryFailureTerminal({ status: 500 })).toBe(false);
        expect(isResourceDeliveryFailureTerminal({ status: 502 })).toBe(false);
        expect(isResourceDeliveryFailureTerminal({ status: 504 })).toBe(false);
        expect(isResourceDeliveryFailureTerminal({ reason: "resource_not_ready", status: 409 })).toBe(false);
        expect(isResourceDeliveryFailureTerminal(new Error("Failed to fetch"))).toBe(false);
        expect(isResourceDeliveryFailureTerminal(new DOMException("Download timed out", "TimeoutError"))).toBe(false);
    });

    test("沿 cause 链识别被包装的终态原因", () => {
        const wrapped = new Error("生成结果保存失败", { cause: { name: "ApiError", status: 503, reason: "resource_origin_private" } });
        expect(isResourceDeliveryFailureTerminal(wrapped)).toBe(true);
    });

    test("资源交付原因映射为可读文案，二次归一化后不再变成“参考素材上传失败”", () => {
        const error = Object.assign(new Error("对象存储源站不可由浏览器直连，请配置公网 OSS 源站或 CDN"), { reason: "resource_origin_private", status: 503 });
        const message = generationErrorMessage(error);
        expect(message).toContain("存储源站无法由浏览器访问");
        // 节点在画布上展示的是已归一化的 errorDetails，再次归一化必须保持不变。
        expect(generationErrorMessage(message)).toBe(message);
    });
});
