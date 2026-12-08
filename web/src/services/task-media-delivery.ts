import { decryptMediaDescriptorPayload, importMediaDescriptorKey, parseMediaDescriptor, type MediaDescriptor, type SealedMediaDescriptor } from "@/lib/media-descriptor";
import { StaleSessionScopeError } from "@/lib/session-scope";
import { getActiveSessionScope, getActiveUserScope } from "@/lib/user-scope";
import { ApiError, http } from "@/services/api/request";
import { resourceFileUrl, resourceStorageKey } from "@/services/api/resources";
import { getCachedResourceObjectUrl, isDirectMediaStorageKey, primeResourceBlobCache } from "@/services/resource-blob-cache";

export class DirectTaskMediaCleanedError extends Error {
    readonly status = 410;

    constructor() {
        super("Task media is no longer available");
        this.name = "DirectTaskMediaCleanedError";
    }
}

export type ResolvedDirectTaskMedia = {
    storageKey: string;
    objectUrl: string;
};

const INLINE_MEDIA_TYPE = /^(?:image|video|audio)\/[a-z0-9][a-z0-9!#$&^_.+-]*$/;

type DeliveryDependencies = {
    readState?: typeof readDirectOutputState;
    getSessionScope: typeof getActiveSessionScope;
    getUserScope: typeof getActiveUserScope;
    getKey: (path: string, config: { signal?: AbortSignal }) => Promise<{ key: string }>;
    fetchMedia: (url: string, init: RequestInit) => Promise<Response>;
    readCachedUrl: typeof getCachedResourceObjectUrl;
    primeCache: typeof primeResourceBlobCache;
};

export function createDirectTaskMediaResolver(deps: DeliveryDependencies) {
    return async (taskID: string, descriptor: MediaDescriptor, signal?: AbortSignal, mirror?: MediaDescriptor | null): Promise<ResolvedDirectTaskMedia> => {
        const { origin, resourceId, sealed } = descriptor;
        const storageKey = `direct-media:${resourceId}`;
        if (origin !== "direct" || !resourceId || !isDirectMediaStorageKey(storageKey) || !taskID.trim() || taskID === "." || taskID === "..") {
            throw new Error("Invalid direct task media descriptor or task ID");
        }

        const scope = deps.getSessionScope();
        const owner = deps.getUserScope();
        const assertCurrent = () => {
            signal?.throwIfAborted();
            if (owner === "guest" || deps.getUserScope() !== owner || deps.getSessionScope() !== scope || (scope && scope.userId !== owner)) {
                throw new StaleSessionScopeError();
            }
        };
        assertCurrent();

        const state = mirror !== undefined && mirror !== null ? { descriptor: mirror, localOnly: false } : await deps.readState?.(resourceId, taskID, signal);
        assertCurrent();
        if (state?.descriptor?.origin === "cleaned") throw new DirectTaskMediaCleanedError();
        if (state?.descriptor?.origin === "store" && state.descriptor.resourceId) {
            // Keep the mirror identity separate. Deleting it must not leave its bytes in the direct-output cache.
            return { storageKey: resourceStorageKey(state.descriptor.resourceId), objectUrl: resourceFileUrl(state.descriptor.resourceId) };
        }

        const cached = await deps.readCachedUrl(storageKey).catch(() => {
            console.warn("读取任务媒体本地缓存失败，将尝试直连交付");
            return "";
        });
        assertCurrent();
        if (cached) return { storageKey, objectUrl: cached };
        if (state?.localOnly) throw new DirectTaskMediaCleanedError();
        if (!sealed) throw new Error("Missing sealed direct task media delivery");

        const { url, expiresAt } = await resolveDeliveryPayload(deps.getKey, taskID, resourceId, sealed, signal, assertCurrent);
        assertCurrent();
        if (expiresAt <= Date.now()) throw new Error("Direct task media delivery has expired");
        const blob = await fetchDirectMedia(deps.fetchMedia, url, descriptor, signal).catch((error: unknown) => {
            assertCurrent();
            throw error;
        });
        assertCurrent();
        const objectUrl = await deps.primeCache(storageKey, blob);
        assertCurrent();
        if (!objectUrl) throw new Error("Could not cache direct task media");
        return { storageKey, objectUrl };
    };
}

/** Resolve a browser-delivered output. The resource Blob cache owns the object URL. */
export const resolveDirectTaskMedia = createDirectTaskMediaResolver({
    readState: readDirectOutputState,
    getSessionScope: getActiveSessionScope,
    getUserScope: getActiveUserScope,
    getKey: http.get<{ key: string }>,
    fetchMedia: (url, init) => fetch(url, init),
    readCachedUrl: getCachedResourceObjectUrl,
    primeCache: primeResourceBlobCache,
});

async function readDirectOutputState(outputId: string, taskId?: string, signal?: AbortSignal) {
    const state = await http.get<{ mediaDescriptor?: unknown; localOnly?: boolean }>(`/task-media/${encodeURIComponent(outputId)}`, { params: { taskId }, signal });
    return { descriptor: state.mediaDescriptor === undefined ? undefined : parseMediaDescriptor(state.mediaDescriptor), localOnly: state.localOnly === true };
}

/** Resolve older canvas and asset records that only carry a direct storage key. */
export async function resolveDirectImageReference(storageKey: string, signal?: AbortSignal) {
    if (!isDirectMediaStorageKey(storageKey)) return null;
    const owner = getActiveUserScope();
    const session = getActiveSessionScope();
    const assertCurrent = () => {
        signal?.throwIfAborted();
        if (owner === "guest" || getActiveUserScope() !== owner || getActiveSessionScope() !== session) throw new StaleSessionScopeError();
    };
    assertCurrent();
    const state = await readDirectOutputState(storageKey.slice("direct-media:".length), undefined, signal);
    assertCurrent();
    if (state.descriptor?.origin === "cleaned") throw new DirectTaskMediaCleanedError();
    if (state.descriptor?.origin === "store" && state.descriptor.resourceId) {
        return { storageKey: resourceStorageKey(state.descriptor.resourceId), objectUrl: resourceFileUrl(state.descriptor.resourceId) };
    }
    const objectUrl = await getCachedResourceObjectUrl(storageKey);
    assertCurrent();
    if (!objectUrl && state.localOnly) throw new DirectTaskMediaCleanedError();
    return { storageKey, objectUrl };
}

async function resolveDeliveryPayload(getKey: DeliveryDependencies["getKey"], taskID: string, resourceId: string, sealed: SealedMediaDescriptor, signal: AbortSignal | undefined, assertCurrent: () => void) {
    let response: { key: string };
    try {
        response = await getKey(`/tasks/${encodeURIComponent(taskID)}/media/${encodeURIComponent(resourceId)}/key`, { signal });
    } catch (error) {
        assertCurrent();
        if (error instanceof ApiError && error.status === 410) throw new DirectTaskMediaCleanedError();
        throw error;
    }
    assertCurrent();
    const key = await importMediaDescriptorKey(response?.key);
    assertCurrent();
    return decryptMediaDescriptorPayload(sealed, key);
}

function inlineMediaType(value?: string | null) {
    const mime = value?.split(";", 1)[0].trim().toLowerCase() ?? "";
    return INLINE_MEDIA_TYPE.test(mime) && mime !== "image/svg" && !mime.endsWith("+xml") ? mime : "";
}

async function fetchDirectMedia(fetchMedia: DeliveryDependencies["fetchMedia"], url: string, descriptor: MediaDescriptor, signal?: AbortSignal) {
    let response: Response;
    try {
        response = await fetchMedia(url, { mode: "cors", credentials: "omit", redirect: "error", referrerPolicy: "no-referrer", cache: "no-store", signal });
    } catch {
        signal?.throwIfAborted();
        // Fetch errors can include the signed upstream URL.
        throw new ApiError("Direct task media download failed", { retryable: true });
    }
    signal?.throwIfAborted();
    if (response.status === 410) throw new DirectTaskMediaCleanedError();
    if (!response.ok) throw new ApiError("Direct task media download failed", { status: response.status });

    const mime = inlineMediaType(response.headers.get("Content-Type"));
    const expected = inlineMediaType(descriptor.mimeType);
    if (response.status === 206 || !mime || (descriptor.mimeType !== undefined && expected !== mime)) {
        throw new Error("Invalid direct task media content type or partial response");
    }

    let blob: Blob;
    try {
        blob = await response.blob();
    } catch {
        signal?.throwIfAborted();
        throw new ApiError("Direct task media body could not be read", { retryable: true });
    }
    if (blob.size === 0 || (descriptor.sizeBytes !== undefined && descriptor.sizeBytes !== blob.size)) {
        throw new Error("Invalid direct task media size");
    }
    return blob.type === mime ? blob : blob.slice(0, blob.size, mime);
}
