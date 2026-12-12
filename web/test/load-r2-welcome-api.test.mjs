import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import vm from "node:vm";

// R2 回归：welcome API 必须与 i18nReady 并行发起，且仅在 /welcome 路径发起；
// welcome chunk 消费的 promise 必须与 main.tsx 缓存的是同一个。
const rawMain = readFileSync(new URL("../src/main.tsx", import.meta.url), "utf8");
const welcomeApp = readFileSync(new URL("../src/welcome-application.tsx", import.meta.url), "utf8");
const mainForVm = rawMain
    .replace(/^import .*;\n/gm, "")
    .replace(/import\.meta\.env\.DEV/g, "false")
    .replace(/import\(/g, "loadModule(");

const KEY = "__yingceWelcomeAvailabilityPromise";
// vm.runInNewContext 会创建独立 realm；用一次宏任务刷新，确保跨域 await 的续体全部执行。
const flush = async () => {
    await new Promise((resolve) => setTimeout(resolve, 0));
};

function boot({ pathname, api, i18n }) {
    const imports = [];
    let appearanceCalls = 0;
    const window = { location: { pathname } };
    const context = {
        window,
        installChunkRecovery() {},
        isIsolatedPrevisRepro: () => false,
        bootstrapAppearance: async () => {
            appearanceCalls++;
        },
        getWelcomeAvailability: api,
        i18nReady: i18n,
        loadModule: async (name) => {
            imports.push(name);
        },
    };
    vm.runInNewContext(mainForVm, context);
    return { window, imports, get appearanceCalls() { return appearanceCalls; } };
}

test("R2: welcome API starts before the i18n gate resolves and is cached for the chunk", async () => {
    let apiCalls = 0;
    let pending;
    let resolveI18n;
    const i18n = new Promise((resolve) => { resolveI18n = resolve; });
    const api = () => {
        apiCalls++;
        pending = Promise.resolve({ welcomeEnabled: true });
        return pending;
    };

    const { window, imports } = boot({ pathname: "/welcome", api, i18n });

    // gate 尚未 resolve：请求已发出，但动态 entry 仍未求值（顶层 translate() 不会固化 key）。
    expect(apiCalls).toBe(1);
    expect(imports).toEqual([]);
    expect(Reflect.get(window, KEY)).toBe(pending);

    resolveI18n();
    await flush();
    expect(imports).toEqual(["./welcome-application"]);
    expect(apiCalls).toBe(1, "welcome chunk must not re-request the API");
});

test("R2: non-welcome paths never request /public/welcome", async () => {
    let apiCalls = 0;
    const { imports, appearanceCalls } = boot({
        pathname: "/projects",
        api: () => {
            apiCalls++;
            return Promise.resolve({ welcomeEnabled: true });
        },
        // 用 undefined 走 typeof 守卫，令 boot 同步跑完（跨 realm resolved promise 的续体
        // 在 bun test 下时序不稳定；gate 行为由上一个用例覆盖）。
        i18n: undefined,
    });
    expect(apiCalls).toBe(0);
    expect(appearanceCalls).toBe(1);
    expect(imports).toEqual(["./application"]);
});

test("R2: welcome-application consumes the cached promise with a standalone fallback", () => {
    const keyOf = (src) => src.match(/WELCOME_AVAILABILITY_KEY\s*=\s*"([^"]+)"/)?.[1];
    expect(keyOf(welcomeApp)).toBe(keyOf(rawMain));
    expect(keyOf(welcomeApp)).toBe(KEY);
    expect(welcomeApp).toContain("Reflect.get(window, WELCOME_AVAILABILITY_KEY)");
    expect(welcomeApp).toContain("cached ?? getWelcomeAvailability()");
});
