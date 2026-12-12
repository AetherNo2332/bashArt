import { describe, expect, test } from "bun:test";

import { BOOTSTRAP_LOCALE, resolveInitialLocale, type InitialLocaleSources } from "@/i18n/initial-locale";

const zh = "zh-CN";
const en = "en-US";

describe("initial locale resolution", () => {
    test("defaults to English before any language can be detected", () => {
        expect(BOOTSTRAP_LOCALE).toBe(en);
        expect(resolveInitialLocale({})).toBe(en);
        expect(resolveInitialLocale({ urlLocale: null, browserLanguages: [] })).toBe(en);
    });

    test("URL ?lang wins over every other source", () => {
        const sources: InitialLocaleSources = {
            urlLocale: "ja-JP",
            storedLocale: "ko-KR",
            browserLanguages: ["fr-FR"],
            browserLanguage: "de-DE",
            systemLocale: "en-GB",
        };
        expect(resolveInitialLocale(sources)).toBe("ja-JP");
    });

    test("stored preference wins over browser and system when no URL is present", () => {
        expect(
            resolveInitialLocale({
                storedLocale: "de-DE",
                browserLanguages: ["ja-JP"],
                browserLanguage: "fr-FR",
                systemLocale: "en-GB",
            }),
        ).toBe("de-DE");
    });

    test("browser languages are tried in preference order before the single language and system locale", () => {
        expect(resolveInitialLocale({ browserLanguages: ["es-ES", "ko-KR", "fr"], systemLocale: "de-DE" })).toBe("ko-KR");
        expect(resolveInitialLocale({ browserLanguage: "ja-JP", systemLocale: "de-DE" })).toBe("ja-JP");
        expect(resolveInitialLocale({ systemLocale: "fr-CA" })).toBe("fr-FR");
    });

    test("skips unsupported and malformed values, falling back to English", () => {
        expect(resolveInitialLocale({ urlLocale: "es-ES", storedLocale: "", browserLanguages: ["pt-BR"], systemLocale: "xx" })).toBe(en);
        expect(resolveInitialLocale({ urlLocale: 123, storedLocale: {}, browserLanguage: undefined })).toBe(en);
    });

    test("maps a browser language to a supported locale by primary tag", () => {
        expect(resolveInitialLocale({ browserLanguages: ["zh-TW"] })).toBe(zh);
        expect(resolveInitialLocale({ browserLanguages: ["en-GB"] })).toBe(en);
    });
});
