import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import { installChunkRecovery } from "@/lib/chunk-recovery";
import { bootstrapAppearance } from "@/services/appearance-bootstrap";
import { isIsolatedPrevisRepro } from "@/lib/dev-repro";
import { i18nReady } from "@/i18n";
import { getWelcomeAvailability } from "@/services/api/welcome";

installChunkRecovery();

// R2: welcome chunk 通过 window 消费这里提前发起的同一个 promise。
// 用 Reflect 读写而非属性声明：welcome-title VM 夹具剥离 import 后会直接执行本文件，
// 不能在这里引入 TS-only 语法（declare/interface/as）。
const WELCOME_AVAILABILITY_KEY = "__yingceWelcomeAvailabilityPromise";

async function boot() {
    const isWelcomeEntry = /^\/welcome\/?$/.test(window.location.pathname);

    // R2: 仅 welcome 路径发起 /public/welcome，并与 i18nReady 并行，省掉 chunk 求值 + gate 之后的一整跳 RTT。
    // typeof 守卫兼容剥离 import 的 VM 测试夹具（welcome-title.harness.mjs）。
    if (isWelcomeEntry && typeof getWelcomeAvailability !== "undefined") {
        const pending = getWelcomeAvailability();
        // 先挂 no-op catch：避免 welcome chunk 求值前出现 unhandled rejection；
        // 真实错误语义仍由 welcome-application 的 await/catch 渲染失败页。
        void pending.catch(() => undefined);
        Reflect.set(window, WELCOME_AVAILABILITY_KEY, pending);
    }

    // 渲染前必须等 i18n 按当前语言加载并 init 完成，否则模块顶层 translate() 会固化 key 字符串。
    // typeof 守卫兼容剥离 import 的 VM 测试夹具（welcome-title.harness.mjs）。
    if (typeof i18nReady !== "undefined") await i18nReady;

    // The public film entry checks its availability independently of workspace bootstrap.
    if (isWelcomeEntry) {
        void bootstrapAppearance().catch(() => undefined);
        void import("./welcome-application");
    } else {
        // The backend-free DEV lab must not make requests before AppProviders isolates it.
        const appearanceReady = isIsolatedPrevisRepro(import.meta.env.DEV, window.location.pathname) ? Promise.resolve() : bootstrapAppearance();
        void appearanceReady.catch(() => undefined);
        void import("./application");
    }
}
void boot();
