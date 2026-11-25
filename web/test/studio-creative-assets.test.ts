import { expect, test } from "bun:test";
import { existsSync, readFileSync } from "node:fs";
import { normalizeSkinDefinition } from "../src/lib/skin-themes";
import { collect, emptyAlbum, openPack } from "../src/pages/canvas/film-cards/catalog";
import { movieCount } from "../src/pages/canvas/film-cards/movie-library";
import { studioThemeAssets } from "../src/themes/studio-theme-assets";
import presets from "../src/themes/studio-theme-presets.json";

const publicFile = (path: string) => new URL(`../public${path}`, import.meta.url);

test("Studio theme presets normalize and bundled illustrations and font subsets are present", () => {
    expect(studioThemeAssets("classic")).toBeUndefined();
    for (const preset of Object.values(presets)) {
        expect(normalizeSkinDefinition(preset).id).toBe(preset.id);
        for (const mode of ["light", "dark"] as const) {
            expect(existsSync(publicFile(studioThemeAssets(preset.id, mode)!.hero))).toBe(true);
        }
        const directory = studioThemeAssets(preset.id)!.directory;
        const fonts = readFileSync(publicFile(`${directory}/fonts.css`), "utf8");
        const urls = [...fonts.matchAll(/url\(["']?(\/[^\s"')]+\.woff2)["']?\)/g)];
        expect(urls.length).toBeGreaterThan(20);
        for (const [, path] of urls) expect(existsSync(publicFile(path))).toBe(true);
    }
});

test("each bundled poster has an author, license and local print", () => {
    const rows = JSON.parse(readFileSync(publicFile("/film-cards/movies/catalog.json"), "utf8"));
    expect(rows).toHaveLength(movieCount);
    expect(new Set(rows.map((row: { id: string }) => row.id)).size).toBe(movieCount);
    for (const { id, file, author, license, licenseUrl, masked } of rows) {
        expect(Boolean(file && author && (license === "Public domain" || licenseUrl.startsWith("https://creativecommons.org/")))).toBe(true);
        expect(existsSync(publicFile(`/film-cards/movies/${id}.webp`))).toBe(true);
        if (masked) expect(existsSync(publicFile(`/film-cards/movies/masks/${id}.png`))).toBe(true);
    }
});

test("reopening a static pack records distinct cards and keeps previous album data immutable", () => {
    const original = emptyAlbum();
    const receipt = openPack("camera", () => 0);
    expect(new Set(receipt.draws.map((draw) => draw.id)).size).toBe(5);
    const opened = collect(original, receipt);
    const reopened = collect(opened, receipt);
    expect(original.counts).toEqual({});
    expect(opened.opened.camera).toBe(1);
    expect(reopened.opened.camera).toBe(2);
    expect(Object.values(reopened.counts).map(({ total }) => total)).toEqual([2, 2, 2, 2, 2]);
});
