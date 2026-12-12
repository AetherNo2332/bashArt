import { afterEach, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";

import { ensureLocaleResources } from "@/i18n";
import { PreferencesPane, normalizeImageCount } from "@/pages/settings/preferences-pane";
import { MAX_GENERATION_BATCH } from "@/lib/generation-batch-limit";
import { defaultConfig } from "@/stores/use-config-store";
import { useLocaleStore } from "@/stores/use-locale-store";
import { useNotificationPreferencesStore } from "@/stores/use-notification-preferences-store";

const previousPreferences = useNotificationPreferencesStore.getState();
const previousLocale = useLocaleStore.getState().locale;

afterEach(() => {
    useNotificationPreferencesStore.setState(previousPreferences);
    useLocaleStore.getState().setLocale(previousLocale);
});

test("notification controls expose their initial preferences without changing saved values", () => {
    const initial = useNotificationPreferencesStore.getInitialState();
    const html = renderToStaticMarkup(<PreferencesPane />);
    const notice = html.match(/<button[^>]*aria-label="生成完成提醒"[^>]*>/)?.[0] ?? "";
    const sound = html.match(/<button[^>]*aria-label="提示音"[^>]*>/)?.[0] ?? "";
    expect(notice).toContain(`aria-checked="${initial.generationNotice}"`);
    expect(sound).toContain(`aria-checked="${initial.generationNotice && initial.generationSound}"`);
    expect(useNotificationPreferencesStore.getState()).toEqual(previousPreferences);
});

test("canvas default image count normalizes illegal input instead of taking the absolute value", () => {
    // 空输入、非数字与 0 回落到设置页默认值。
    expect(normalizeImageCount("")).toBe(String(defaultConfig.canvasImageCount));
    expect(normalizeImageCount("   ")).toBe(String(defaultConfig.canvasImageCount));
    expect(normalizeImageCount("abc")).toBe(String(defaultConfig.canvasImageCount));
    expect(normalizeImageCount("0")).toBe(String(defaultConfig.canvasImageCount));
    // 负数按非法输入回落 1，不再被静默解释成生成 3 张。
    expect(normalizeImageCount("-3")).toBe("1");
    // 合法值保留，小数向下取整。
    expect(normalizeImageCount("4")).toBe("4");
    expect(normalizeImageCount("3.9")).toBe("3");
    // 超限收敛到硬上限。
    expect(normalizeImageCount(String(MAX_GENERATION_BATCH + 5))).toBe(String(MAX_GENERATION_BATCH));
});

test("preference controls follow the interface language while theme remains fixed dark", async () => {
    // 测试预载只加载 zh-CN；未挂载 en-US 资源时 i18n 会跳过切换，断言会读到中文文案。
    await ensureLocaleResources("en-US");
    useLocaleStore.getState().setLocale("en-US");
    const html = renderToStaticMarkup(<PreferencesPane />);
    expect(html).toContain('role="combobox"');
    expect(html).toContain('aria-label="Choose interface language"');
    expect(html).toContain("Dark");
    expect(html).not.toContain("settings.preferences.");
    expect(html.match(/role="switch"/g)).toHaveLength(2);
});
