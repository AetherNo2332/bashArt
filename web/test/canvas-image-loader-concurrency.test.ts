import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import { CANVAS_IMAGE_CONCURRENCY_LIMITS, canvasImagePreparationStats, prepareCanvasImage, resolveImageConcurrency } from "@/services/canvas-image-loader";

class FakeImage {
    static instances: FakeImage[] = [];
    decoding = "sync";
    naturalWidth = 64;
    naturalHeight = 64;
    complete = false;
    onload: ((event: Event) => void) | null = null;
    onerror: ((event: Event) => void) | null = null;
    private source = "";

    set src(value: string) {
        this.source = value;
        FakeImage.instances.push(this);
    }
    get src() {
        return this.source;
    }
    removeAttribute() {}
    decode() {
        return Promise.resolve();
    }
    finish() {
        this.complete = true;
        this.onload?.(new Event("load"));
    }
}

const originalImageDescriptor = Object.getOwnPropertyDescriptor(globalThis, "Image");
const defineImage = (value: unknown) => Object.defineProperty(globalThis, "Image", { value, configurable: true, writable: true });
let sequence = 0;
const nextSrc = (prefix: string) => `${prefix}-${Date.now()}-${sequence++}`;
const drain = async (promises: Promise<HTMLImageElement>[]) => {
    await Promise.all(promises);
};

describe("canvas image adaptive concurrency", () => {
    beforeEach(() => {
        FakeImage.instances = [];
        defineImage(FakeImage);
    });
    afterEach(() => {
        defineImage(originalImageDescriptor?.value);
    });

    test("hint resolves to 4 for large/default and 8 for small/thumbnail", () => {
        expect(resolveImageConcurrency()).toBe(CANVAS_IMAGE_CONCURRENCY_LIMITS.large);
        expect(resolveImageConcurrency({ variant: "original" })).toBe(CANVAS_IMAGE_CONCURRENCY_LIMITS.large);
        expect(resolveImageConcurrency({ width: 1024, height: 768 })).toBe(CANVAS_IMAGE_CONCURRENCY_LIMITS.large);
        expect(resolveImageConcurrency({ variant: "original", width: 36, height: 36 })).toBe(CANVAS_IMAGE_CONCURRENCY_LIMITS.large);
        expect(resolveImageConcurrency({ variant: "thumbnail" })).toBe(CANVAS_IMAGE_CONCURRENCY_LIMITS.small);
        expect(resolveImageConcurrency({ width: 256, height: 128 })).toBe(CANVAS_IMAGE_CONCURRENCY_LIMITS.small);
    });

    test("12 thumbnails run 8 at a time instead of 4", async () => {
        const controllers = Array.from({ length: 12 }, () => new AbortController());
        const promises = controllers.map((controller, index) => prepareCanvasImage(nextSrc(`thumb-${index}`), controller.signal, 5_000, { variant: "thumbnail" }));

        expect(canvasImagePreparationStats()).toMatchObject({ active: 8, queued: 4, limit: 8, largeActive: 0 });
        for (const image of FakeImage.instances.slice(0, 4)) image.finish();
        await drain(promises.slice(0, 4));
        expect(canvasImagePreparationStats()).toMatchObject({ active: 8, queued: 0 });

        for (const image of FakeImage.instances.slice(4)) image.finish();
        await drain(promises);
        expect(canvasImagePreparationStats()).toMatchObject({ active: 0, queued: 0, largeActive: 0 });
    });

    test("large images stay at 4 even while thumbnails occupy the remaining slots", async () => {
        const controllers = Array.from({ length: 12 }, () => new AbortController());
        const promises = controllers.map((controller, index) =>
            prepareCanvasImage(nextSrc(index < 6 ? "large" : "thumb"), controller.signal, 5_000, index < 6 ? { variant: "original" } : { variant: "thumbnail" }),
        );

        expect(canvasImagePreparationStats()).toMatchObject({ active: 8, queued: 4, largeActive: 4, largeLimit: 4 });
        FakeImage.instances[0].finish();
        FakeImage.instances[4].finish();
        await drain([promises[0], promises[6]]);
        expect(canvasImagePreparationStats()).toMatchObject({ active: 8, queued: 2, largeActive: 4 });

        for (let round = 0; round < 20 && canvasImagePreparationStats().active > 0; round += 1) {
            for (const image of FakeImage.instances) if (!image.complete) image.finish();
            await new Promise((resolve) => setTimeout(resolve, 0));
        }
        await drain(promises);
        expect(canvasImagePreparationStats()).toMatchObject({ active: 0, queued: 0, largeActive: 0 });
    });
});
