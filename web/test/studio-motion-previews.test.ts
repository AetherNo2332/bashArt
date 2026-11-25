import { expect, test } from "bun:test";
import { resolveStudioToolMedia } from "../src/lib/canvas/studio-motion-previews";

test("only known built-in motion tools receive Studio media", () => {
    const tool = { type: "motion", source: "builtin", labelEn: "static_shot", cover: "original.webp", mediaUrl: "original.mp4" };
    expect(resolveStudioToolMedia(tool)).toEqual({ cover: "/studio-motion/v1/static_shot.webp", mediaUrl: "/studio-motion/v1/static_shot.mp4" });
    for (const change of [{ source: "user" }, { labelEn: "unknown" }, { type: "style" }]) {
        expect(resolveStudioToolMedia({ ...tool, ...change })).toEqual({ cover: tool.cover, mediaUrl: tool.mediaUrl });
    }
});
