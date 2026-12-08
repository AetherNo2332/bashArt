import { describe, expect, test } from "bun:test";
import { generationNoticeThumbnail } from "@/lib/generation-notice";
import type { MediaDescriptor } from "@/lib/media-descriptor";
import { workbenchTaskOutputs } from "@/pages/workbench/workbench-batches";
import { taskPosterURL, taskPreviewURL, type GenerationTask } from "@/services/api/task-center";

const storedVideo: MediaDescriptor = { origin: "store", resourceId: "video-1" };
const storedPoster: MediaDescriptor = { origin: "store", resourceId: "poster-1" };
const summary: GenerationTask = {
    id: "task-1",
    type: "canvas_video",
    status: "succeeded",
    prompt: "",
    attempts: 1,
    createdAt: "2026-12-08",
    updatedAt: "2026-12-08",
    previewKind: "video",
    previewMedia: storedVideo,
    previewPosterMedia: storedPoster,
};

describe("task summary media", () => {
    test("stored preview and poster resolve independently to same-origin resource paths", () => {
        expect(taskPreviewURL(summary)).toBe("/api/resources/video-1/file");
        expect(taskPosterURL(summary)).toBe("/api/resources/poster-1/file");
        expect(taskPreviewURL({})).toBeUndefined();
        expect(taskPosterURL({ previewPosterMedia: { origin: "store" } })).toBeUndefined();
    });

    test("direct and cleaned descriptors never produce synchronous URLs", () => {
        const direct: MediaDescriptor = { origin: "direct", resourceId: "output-1", sealed: { iv: "opaque-iv", ciphertext: "opaque-payload" } };
        const cleaned: MediaDescriptor = { origin: "cleaned", resourceId: "output-2" };
        for (const media of [direct, cleaned]) {
            expect(taskPreviewURL({ previewMedia: media })).toBeUndefined();
            expect(taskPosterURL({ previewPosterMedia: media })).toBeUndefined();
        }
    });

    test("notices use the poster for video and the preview for images", () => {
        expect(generationNoticeThumbnail(summary)).toBe("/api/resources/poster-1/file");
        expect(generationNoticeThumbnail({ ...summary, previewPosterMedia: undefined })).toBe("");
        expect(generationNoticeThumbnail({ previewKind: "image", previewMedia: storedPoster })).toBe("/api/resources/poster-1/file");
    });

    test("workbench summary fallback retains video playback and poster variants", () => {
        expect(workbenchTaskOutputs(summary, "video")).toEqual([
            expect.objectContaining({
                resourceId: "video-1",
                url: expect.stringContaining("/resources/video-1/file?variant=playback"),
                posterUrl: expect.stringContaining("/resources/poster-1/file?variant=thumbnail"),
            }),
        ]);
        expect(workbenchTaskOutputs({ ...summary, previewMedia: { origin: "direct", resourceId: "output-1" } }, "video")).toEqual([]);
    });
});
