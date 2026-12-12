import { create } from "zustand";
import { persist } from "zustand/middleware";

import { collectBrowserLocaleSources, resolveInitialLocale } from "@/i18n/initial-locale";
import { isAppLocale, type AppLocale } from "@/i18n/locales";

type LocaleStore = {
    locale: AppLocale;
    setLocale: (locale: AppLocale) => void;
};

/** 界面语言是本设备的小型偏好，保存在 localStorage；首次访问按 URL / 浏览器 / 系统语言选择，读不到时先加载英文。 */
export const useLocaleStore = create<LocaleStore>()(
    persist(
        (set) => ({
            locale: resolveInitialLocale(),
            // 写入前校验，防止非法值经同步或旧数据进入 i18next。
            setLocale: (next) => set((state) => (isAppLocale(next) ? { locale: next } : state)),
        }),
        {
            name: "yingce:locale",
            merge: (persisted, current) => {
                const stored = (persisted || {}) as Partial<LocaleStore>;
                // 已保存偏好作为一个来源参与统一优先级：URL ?lang= 可覆盖它，其余情况仍以用户偏好为准。
                const locale = resolveInitialLocale({ ...collectBrowserLocaleSources(), storedLocale: stored.locale });
                return { ...current, locale };
            },
        },
    ),
);
