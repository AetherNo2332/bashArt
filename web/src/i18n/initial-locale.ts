import { matchAppLocale, type AppLocale } from "@/i18n/locales";

/**
 * 侦测到任何受支持语言之前使用的初始默认语言。
 * 界面先以英文加载，读到浏览器 / 系统语言后再切到用户语言；全都读不到时保留英文。
 */
export const BOOTSTRAP_LOCALE: AppLocale = "en-US";

/** 初始语言侦测的全部来源。字段均为原始值，统一由 matchAppLocale 校验映射。 */
export type InitialLocaleSources = {
    /** URL 查询参数 lang 的原始值，如 ?lang=ja-JP。 */
    urlLocale?: string | null;
    /** 本设备已保存的界面语言原始值。 */
    storedLocale?: unknown;
    /** navigator.languages，按用户偏好排序。 */
    browserLanguages?: readonly string[];
    /** navigator.language。 */
    browserLanguage?: string;
    /** Intl 解析出的系统 locale。 */
    systemLocale?: string;
};

/** 从浏览器全局环境采集来源；已保存偏好由调用方注入，避免与持久化存储重复读取。 */
export function collectBrowserLocaleSources(): InitialLocaleSources {
    if (typeof window === "undefined") return {};
    let urlLocale: string | null = null;
    try {
        urlLocale = new URLSearchParams(window.location.search).get("lang");
    } catch {
        urlLocale = null;
    }
    let systemLocale: string | undefined;
    try {
        systemLocale = new Intl.DateTimeFormat().resolvedOptions().locale;
    } catch {
        systemLocale = undefined;
    }
    return {
        urlLocale,
        browserLanguages: typeof navigator !== "undefined" ? navigator.languages : undefined,
        browserLanguage: typeof navigator !== "undefined" ? navigator.language : undefined,
        systemLocale,
    };
}

/**
 * 按优先级解析初始界面语言：
 * URL ?lang= > 已保存偏好 > navigator.languages > navigator.language > 系统 locale > 英文默认。
 * 纯读取、来源可注入，供应用启动与单元测试共用同一决策逻辑。
 */
export function resolveInitialLocale(sources: InitialLocaleSources = collectBrowserLocaleSources()): AppLocale {
    const ordered: unknown[] = [
        sources.urlLocale,
        sources.storedLocale,
        ...(sources.browserLanguages ?? []),
        sources.browserLanguage,
        sources.systemLocale,
    ];
    for (const value of ordered) {
        const matched = matchAppLocale(typeof value === "string" ? value : undefined);
        if (matched) return matched;
    }
    return BOOTSTRAP_LOCALE;
}
