import i18next from "i18next";
import { initReactI18next } from "react-i18next";

import { useLocaleStore } from "@/stores/use-locale-store";
import type { AppLocale } from "./locales";
import { loadLocaleResources } from "./resources";

/**
 * 应用唯一的 i18next 实例。语言来自 useLocaleStore（本设备偏好，首次按浏览器语言）。
 * 启动期只加载当前语言的文案 chunk，随后仍以 initAsync:false 同步 init，保证 t() 全部同步可用。
 */
export const i18n = i18next.createInstance();

let ready: Promise<void> | undefined;

/** 启动期 ready gate：所有 importer 必须在渲染前 await 它，避免模块级 translate() 固化 key 字符串。 */
export const i18nReady = (ready ??= (async () => {
    const locale = useLocaleStore.getState().locale;
    const resources = await loadLocaleResources(locale);
    await i18n.use(initReactI18next).init({
        resources: { [locale]: resources },
        lng: locale,
        fallbackLng: false,
        initAsync: false,
        returnNull: false,
        interpolation: { escapeValue: false },
    });
    useLocaleStore.subscribe((state, previous) => {
        // 未加载的语言不切换，避免 i18n.language 指向无资源语言后显示 key 字符串。
        if (state.locale !== previous.locale && i18n.hasResourceBundle(state.locale, "translation")) {
            void i18n.changeLanguage(state.locale);
        }
    });
})());

/**
 * 测试用：为尚未加载的语言补挂资源包；生产路径不调用（switchLocale 走整页 reload）。
 */
export async function ensureLocaleResources(locale: AppLocale): Promise<void> {
    if (i18n.hasResourceBundle(locale, "translation")) return;
    const resources = await loadLocaleResources(locale);
    i18n.addResourceBundle(locale, "translation", resources.translation, true, true);
}

/** 当前界面语言；用于 Intl 日期与数字格式化。 */
export function currentLocale(): AppLocale {
    return useLocaleStore.getState().locale;
}

/** 非组件代码（服务层、工具函数）使用的翻译函数。 */
export function translate(key: string, options?: Record<string, unknown>): string {
    return i18n.t(key, options) as string;
}

/**
 * 用户切换界面语言：保存偏好后整页刷新。部分文案在模块加载或缓存数据里生成，
 * 只靠组件重渲染会出现新旧语言混排；刷新保证整页使用同一种语言。
 */
export function switchLocale(next: AppLocale) {
    if (next === currentLocale()) return;
    useLocaleStore.getState().setLocale(next);
    if (typeof window !== "undefined") window.location.reload();
}
