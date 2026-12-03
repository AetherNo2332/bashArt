import { create } from "zustand";
import { persist } from "zustand/middleware";

export type ThemeName = "light" | "dark";

type ThemeStore = {
    theme: ThemeName;
    setTheme: (theme: ThemeName) => void;
};

export const useThemeStore = create<ThemeStore>()(
    persist(
        (set) => ({
            theme: "dark",
            // 远程偏好同步和旧版入口也必须遵循固定深色外观。
            setTheme: () => set({ theme: "dark" }),
        }),
        {
            name: "yingce:theme_store",
            merge: (_persisted, current) => ({ ...current, theme: "dark" }),
        },
    ),
);
