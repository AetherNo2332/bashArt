import type { ResourceLanguage } from "i18next";

import type { AppLocale } from "./locales";

/**
 * 按语言聚合的资源适配器：每个 locale 独立成 chunk，首屏只加载当前语言的一份。
 * 这里只保留动态 import，禁止任何静态 import resources.*，否则会被并回 entry。
 */
const LOADERS: Record<AppLocale, () => Promise<{ resources: ResourceLanguage }>> = {
    "zh-CN": () => import("./resources.zh-CN"),
    "en-US": () => import("./resources.en-US"),
    "fr-FR": () => import("./resources.fr-FR"),
    "de-DE": () => import("./resources.de-DE"),
    "ja-JP": () => import("./resources.ja-JP"),
    "ko-KR": () => import("./resources.ko-KR"),
};

/** 加载指定语言的完整文案包（公共目录 + 全部区域命名空间）。 */
export async function loadLocaleResources(locale: AppLocale): Promise<ResourceLanguage> {
    const { resources } = await LOADERS[locale]();
    return resources;
}
