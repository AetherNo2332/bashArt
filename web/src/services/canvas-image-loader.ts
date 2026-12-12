import { getActiveUserScope } from "@/lib/user-scope";

/** 大图保留原有保守预算；缩略图可以共用空闲槽位把整体并发提到 8。 */
export const CANVAS_IMAGE_CONCURRENCY_LIMITS = { large: 4, small: 8, total: 8 } as const;
const IMAGE_PREPARATION_TIMEOUT_MS = 60_000;
const MAX_CACHED_IMAGES = 48;
const MAX_CACHED_PIXELS = 16_000_000;
const IMAGE_CACHE_TTL_MS = 60_000;
/** 已知边长不超过该值时按缩略图处理；没有尺寸信息时由 variant 决定。 */
const SMALL_IMAGE_MAX_EDGE_PX = 256;

export type CanvasImagePreparationHint = {
    /** 资源访问用途：thumbnail 走高并发，original/playback（默认）走保守并发。 */
    variant?: string;
    /** 调用方已知的展示边长（CSS px）；两者都小于等于阈值时按缩略图处理。 */
    width?: number;
    height?: number;
};

/** 纯函数，便于测试断言自适应并发判据；缺省保持向后兼容的 4 并发。 */
export function resolveImageConcurrency(hint?: CanvasImagePreparationHint): number {
    if (hint?.variant === "original") return CANVAS_IMAGE_CONCURRENCY_LIMITS.large;
    const { width, height } = hint || {};
    if (typeof width === "number" && typeof height === "number" && width > 0 && height > 0) {
        return Math.max(width, height) <= SMALL_IMAGE_MAX_EDGE_PX ? CANVAS_IMAGE_CONCURRENCY_LIMITS.small : CANVAS_IMAGE_CONCURRENCY_LIMITS.large;
    }
    if (hint?.variant === "thumbnail") return CANVAS_IMAGE_CONCURRENCY_LIMITS.small;
    return CANVAS_IMAGE_CONCURRENCY_LIMITS.large;
}

type SharedPreparation = { controller: AbortController; promise: Promise<HTMLImageElement>; consumers: number };
const preparations = new Map<string, SharedPreparation>();
const preparedImages = new Map<string, { image: HTMLImageElement; pixels: number; expiresAt: number }>();
let preparedPixels = 0;
let preparationScope = "";

/** Share work across nodes and LOD remounts without letting one consumer cancel the others. */
export function prepareCanvasImage(
    src: string,
    signal: AbortSignal,
    timeoutMs = IMAGE_PREPARATION_TIMEOUT_MS,
    hint?: CanvasImagePreparationHint,
): Promise<HTMLImageElement> {
    if (signal.aborted) return Promise.reject(abortError());
    const concurrency = resolveImageConcurrency(hint);
    const scope = getActiveUserScope();
    if (scope !== preparationScope) {
        preparationScope = scope;
        preparedImages.clear();
        preparedPixels = 0;
        for (const pending of preparations.values()) pending.controller.abort();
        preparations.clear();
    }
    for (const [key, value] of preparedImages) {
        if (value.expiresAt <= Date.now()) {
            preparedPixels -= value.pixels;
            preparedImages.delete(key);
        }
    }
    const cached = preparedImages.get(src);
    if (cached) {
        preparedImages.delete(src);
        preparedImages.set(src, cached);
        return Promise.resolve(cached.image);
    }
    let pending = preparations.get(src);
    if (!pending) {
        const controller = new AbortController();
        const entry: SharedPreparation = { controller, consumers: 0, promise: enqueueCanvasImage(src, controller.signal, timeoutMs, concurrency) };
        entry.promise = entry.promise
            .then((image) => {
                if (controller.signal.aborted || scope !== getActiveUserScope() || preparations.get(src) !== entry) throw abortError();
                const pixels = image.naturalWidth * image.naturalHeight;
                if (pixels > 0 && pixels <= MAX_CACHED_PIXELS && !src.startsWith("blob:")) {
                    while (preparedImages.size >= MAX_CACHED_IMAGES || preparedPixels + pixels > MAX_CACHED_PIXELS) {
                        const oldest = preparedImages.keys().next().value;
                        if (oldest === undefined) break;
                        preparedPixels -= preparedImages.get(oldest)!.pixels;
                        preparedImages.delete(oldest);
                    }
                    preparedImages.set(src, { image, pixels, expiresAt: Date.now() + IMAGE_CACHE_TTL_MS });
                    preparedPixels += pixels;
                }
                return image;
            })
            .finally(() => {
                if (preparations.get(src) === entry) preparations.delete(src);
            });
        pending = entry;
        preparations.set(src, pending);
    }
    const shared = pending;
    shared.consumers += 1;
    return new Promise((resolve, reject) => {
        let settled = false;
        const finish = (image?: HTMLImageElement, error?: unknown) => {
            if (settled) return;
            settled = true;
            signal.removeEventListener("abort", onAbort);
            shared.consumers -= 1;
            if (error !== undefined) reject(error);
            else resolve(image!);
        };
        const onAbort = () => {
            finish(undefined, abortError());
            // React can immediately remount the same image. Allow that consumer
            // to join before cancelling an otherwise unreferenced job.
            queueMicrotask(() => {
                if (shared.consumers === 0 && preparations.get(src) === shared) {
                    preparations.delete(src);
                    shared.controller.abort();
                }
            });
        };
        signal.addEventListener("abort", onAbort, { once: true });
        shared.promise.then(
            (image) => finish(image),
            (error) => finish(undefined, error),
        );
    });
}

type ImagePreparationJob = {
    src: string;
    signal: AbortSignal;
    resolve: (image: HTMLImageElement) => void;
    reject: (error: unknown) => void;
    started: boolean;
    settled: boolean;
    image?: HTMLImageElement;
    timeout?: ReturnType<typeof setTimeout>;
    timeoutMs: number;
    limit: number;
    large: boolean;
    onAbort: () => void;
};

const queue: ImagePreparationJob[] = [];
let activePreparations = 0;
let activeLargePreparations = 0;

// 正在真正下载/解码的图片地址（受并发上限约束：总并发最多 8，大图最多 4）。
// 加载骨架只给这些节点播放微光：排队中的上百个节点若同时播放整块尺寸的动画图层，平移缩放会明显掉帧。
const activeSources = new Map<string, number>();
const activeListeners = new Set<() => void>();

function markActiveSource(src: string, delta: 1 | -1) {
    const next = (activeSources.get(src) || 0) + delta;
    if (next > 0) activeSources.set(src, next);
    else activeSources.delete(src);
    activeListeners.forEach((listener) => listener());
}

export function subscribeCanvasImageActivity(listener: () => void) {
    activeListeners.add(listener);
    return () => activeListeners.delete(listener);
}

export function isCanvasImageActive(src: string) {
    return Boolean(src && activeSources.has(src));
}

/** Load and decode one image under a shared concurrency budget. Queued work is cancellable. */
function enqueueCanvasImage(src: string, signal: AbortSignal, timeoutMs: number, limit: number): Promise<HTMLImageElement> {
    if (signal.aborted) return Promise.reject(abortError());
    return new Promise((resolve, reject) => {
        const job: ImagePreparationJob = {
            src,
            signal,
            resolve,
            reject,
            started: false,
            settled: false,
            timeoutMs,
            limit,
            large: limit <= CANVAS_IMAGE_CONCURRENCY_LIMITS.large,
            onAbort: () => {},
        };
        job.onAbort = () => {
            if (job.settled) return;
            if (!job.started) {
                const index = queue.indexOf(job);
                if (index >= 0) queue.splice(index, 1);
                settle(job, undefined, abortError());
                return;
            }
            job.image?.removeAttribute("src");
            settle(job, undefined, abortError());
        };
        signal.addEventListener("abort", job.onAbort, { once: true });
        queue.push(job);
        pump();
    });
}

export function canvasImagePreparationStats() {
    return {
        active: activePreparations,
        queued: queue.length,
        limit: CANVAS_IMAGE_CONCURRENCY_LIMITS.total,
        largeActive: activeLargePreparations,
        largeLimit: CANVAS_IMAGE_CONCURRENCY_LIMITS.large,
    };
}

function pump() {
    while (activePreparations < CANVAS_IMAGE_CONCURRENCY_LIMITS.total && queue.length) {
        // 大图槽位满时跳过它先启动缩略图，避免队头阻塞；大图自身仍受 4 并发上限。
        const index = queue.findIndex((job) => !job.settled && !job.signal.aborted && (!job.large || activeLargePreparations < CANVAS_IMAGE_CONCURRENCY_LIMITS.large));
        if (index < 0) break;
        const job = queue.splice(index, 1)[0];
        if (job.settled || job.signal.aborted) {
            settle(job, undefined, abortError());
            continue;
        }
        job.started = true;
        activePreparations += 1;
        if (job.large) activeLargePreparations += 1;
        markActiveSource(job.src, 1);
        job.timeout = setTimeout(() => {
            job.image?.removeAttribute("src");
            settle(job, undefined, new Error("图片加载或解码超时"));
        }, job.timeoutMs);

        const image = new Image();
        job.image = image;
        image.decoding = "async";
        image.onload = () => {
            if (job.settled || job.signal.aborted) return;
            image.onload = null;
            void image.decode().then(
                () => settle(job, image),
                (error) => settle(job, undefined, error),
            );
        };
        image.onerror = () => settle(job, undefined, new Error("图片加载失败"));
        image.src = job.src;
        if (image.complete && image.naturalWidth > 0) image.onload?.call(image, new Event("load"));
    }
}

function settle(job: ImagePreparationJob, image?: HTMLImageElement, error?: unknown) {
    if (job.settled) return;
    job.settled = true;
    job.signal.removeEventListener("abort", job.onAbort);
    if (job.timeout) clearTimeout(job.timeout);
    if (job.image) {
        job.image.onload = null;
        job.image.onerror = null;
    }
    if (job.started) {
        activePreparations = Math.max(0, activePreparations - 1);
        if (job.large) activeLargePreparations = Math.max(0, activeLargePreparations - 1);
        markActiveSource(job.src, -1);
        pump();
    }
    if (error !== undefined) job.reject(error);
    else if (image) job.resolve(image);
    else job.reject(new Error("图片准备未完成"));
}

function abortError() {
    return new DOMException("图片准备已取消", "AbortError");
}
