import { create } from "zustand";

type HomeLandingChromeState = {
    landingActive: boolean;
    setLandingActive: (active: boolean) => void;
};

/**
 * 创作首页处于空态着陆页（v0 布局）时收起全局工作台侧边栏与面包屑顶栏；
 * 一旦进入生成会话流或切换到其他路由，立即恢复标准工作台外壳。
 */
export const useHomeLandingChromeStore = create<HomeLandingChromeState>()((set) => ({
    landingActive: false,
    setLandingActive: (landingActive) => set({ landingActive }),
}));
