import { describe, expect, test } from "bun:test";
import { applySkinTheme, DEFAULT_CLASSIC_SKIN, duplicateSkinDefinition, getSkinButtonAppearance, isSkinButtonFill, normalizeSkinDefinition } from "../src/lib/skin-themes";

describe("theme primary button fills", () => {
    test("classic primary is ink in light and Studio's gold gradient in dark", () => {
        expect(getSkinButtonAppearance(DEFAULT_CLASSIC_SKIN, "light")).toEqual({
            background: "#171717",
            hover: "#303030",
            active: "#404040",
            foreground: "#ffffff",
        });
        // 深色是 Studio 黑金：115 度香槟金渐变 + 深色文字，不再是灰阶。
        const dark = getSkinButtonAppearance(DEFAULT_CLASSIC_SKIN, "dark");
        expect(dark.background).toBe("linear-gradient(115deg, #eed3a3, #caa875)");
        expect(dark.foreground).toBe("#20180f");
        expect(JSON.stringify(dark)).not.toMatch(/#f5f5f5|#171717/i);
    });

    test("classic leaves light button variables to globals.css and gold-fills dark", () => {
        const build = () => {
            const values = new Map<string, string>();
            const doc = {
                documentElement: {
                    dataset: {},
                    style: {
                        removeProperty: (key: string) => values.delete(key),
                        setProperty: (key: string, value: string) => values.set(key, value),
                    },
                },
            } as unknown as Document;
            return { values, doc };
        };

        const light = build();
        light.values.set("--button-primary-bg", "stale");
        applySkinTheme(DEFAULT_CLASSIC_SKIN, "light", light.doc);
        expect(light.values.size).toBe(0);

        // 深色是 Studio 的黑金渐变主按钮（#eed3a3 -> #caa875），不是灰阶纯色。
        const dark = build();
        applySkinTheme(DEFAULT_CLASSIC_SKIN, "dark", dark.doc);
        expect(dark.values.get("--button-primary-bg")).toContain("#eed3a3");
        expect(dark.values.get("--button-primary-bg")).toContain("#caa875");
        expect(dark.values.get("--button-primary-fg")).toBe("#20180f");
    });

    test("copies have independent fills and switching to solid clears every gradient state", () => {
        const skin = duplicateSkinDefinition(DEFAULT_CLASSIC_SKIN, ["classic"]);
        skin.tokens.buttons.light.mode = "gradient";
        skin.tokens.buttons.light.angle = 45;
        skin.tokens.buttons.light.start = "#123456";
        expect(DEFAULT_CLASSIC_SKIN.tokens.buttons.light.angle).toBe(180);
        expect(DEFAULT_CLASSIC_SKIN.tokens.buttons.light.mode).toBe("solid");
        expect(skin.tokens.buttons.dark.angle).toBe(180);
        expect(getSkinButtonAppearance(skin, "light").background).toBe("linear-gradient(45deg, #123456, #18181b)");
        const values = new Map<string, string>();
        const doc = {
            documentElement: {
                dataset: {},
                style: {
                    removeProperty: (key: string) => values.delete(key),
                    setProperty: (key: string, value: string) => values.set(key, value),
                },
            },
        } as unknown as Document;
        applySkinTheme(skin, "light", doc);
        expect(values.get("--button-primary-bg")).toBe("linear-gradient(45deg, #123456, #18181b)");
        skin.tokens.buttons.light.mode = "solid";
        Object.assign(skin.tokens.light, { primary: "#123456", primaryHover: "#234567", primaryActive: "#345678", primaryForeground: "#ffffff" });
        applySkinTheme(skin, "light", doc);
        expect(values.get("--button-primary-bg")).toBe("#123456");
        expect(values.get("--button-primary-hover-bg")).toBe("#234567");
        expect(values.get("--button-primary-active-bg")).toBe("#345678");
        applySkinTheme(DEFAULT_CLASSIC_SKIN, "dark", doc);
        // 切回经典深色后不能留下自定义主题的颜色，而是被 Studio 黑金调色板整体覆盖。
        expect(values.get("--background")).toBe("#101011");
        expect(values.get("--primary")).toBe("#dfc294");
        expect(values.get("--button-primary-fg")).toBe("#20180f");
    });

    test("legacy themes without fills fall back to solid primary actions", () => {
        for (const original of [DEFAULT_CLASSIC_SKIN, duplicateSkinDefinition(DEFAULT_CLASSIC_SKIN, ["classic"])]) {
            const legacy = JSON.parse(JSON.stringify(original));
            delete legacy.tokens.buttons;
            const normalized = normalizeSkinDefinition(legacy);
            expect(normalized.tokens.buttons.light.mode).toBe("solid");
            expect(normalized.tokens.buttons.dark.mode).toBe("solid");
        }
    });

    test("invalid modes, angles and CSS injection cannot become runtime gradients", () => {
        for (const patch of [{ mode: "url(x)" }, { angle: 361 }, { angle: -1 }, { angle: 1.5 }, { angle: NaN }, { start: "red; background:url(x)" }, { foreground: "white" }]) {
            const skin = duplicateSkinDefinition(DEFAULT_CLASSIC_SKIN, ["classic"]);
            Object.assign(skin.tokens.buttons.light, { mode: "gradient" }, patch);
            expect(isSkinButtonFill(skin.tokens.buttons.light)).toBe(false);
            expect(getSkinButtonAppearance(normalizeSkinDefinition(skin), "light").background).toBe(skin.tokens.light.primary);
        }
    });
});
