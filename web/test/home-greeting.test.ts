import { expect, test } from "bun:test";
import { resolve } from "node:path";

import { ensureLocaleResources, i18n } from "../src/i18n";
import { getHomeGreeting } from "../src/pages/create/home-greeting";

test("本地时段在清晨、上午、午间、下午、晚间和深夜的边界切换", () => {
    const periods = [
        [0, "夜深了"],
        [4, "夜深了"],
        [5, "早安"],
        [8, "早安"],
        [9, "上午好"],
        [11, "上午好"],
        [12, "午安"],
        [13, "午安"],
        [14, "下午好"],
        [17, "下午好"],
        [18, "晚上好"],
        [22, "晚上好"],
        [23, "夜深了"],
    ] as const;
    for (const [hour, expected] of periods) {
        expect(getHomeGreeting(new Date(2026, 11, 4, hour), 0).salutation).toBe(expected);
    }
});

test("周五进入周末和跨周时使用对应星期的文案", () => {
    for (const [day, weekday] of [
        [4, "周五"],
        [5, "周六"],
        [6, "周日"],
        [7, "周一"],
    ] as const) {
        expect(getHomeGreeting(new Date(2026, 11, day, 15), 0).weekday).toBe(weekday);
    }
});

test("随机模板都在同一个主标题中保留星期、时段和用户名位置", () => {
    const now = new Date(2026, 11, 4, 15);
    const first = getHomeGreeting(now, 0);
    const last = getHomeGreeting(now, 0.99);
    expect(first.template).toBe("home.greeting.standard");
    expect(first.salutation).toBe("下午好");
    expect(last.template).toBe("home.greeting.personal");
    expect(last.salutation).toBe("午后好");
});

test("星期和时段遵循明确指定的六种界面语言", async () => {
    // 按需加载契约下只有当前语言有 bundle；显式指定语言前须先挂载，测后移除以免污染单例。
    const extra = ["en-US", "fr-FR", "de-DE", "ja-JP", "ko-KR"] as const;
    try {
        await Promise.all(["zh-CN", ...extra].map((code) => ensureLocaleResources(code as never)));
        const now = new Date(2026, 11, 4, 15);
        for (const [locale, weekday, salutation] of [
            ["zh-CN", "周五", "下午好"],
            ["en-US", "Friday", "Good afternoon"],
            ["fr-FR", "vendredi", "Bon après-midi"],
            ["de-DE", "Freitag", "Guten Nachmittag"],
            ["ja-JP", "金曜日", "こんにちは"],
            ["ko-KR", "금요일", "좋은 오후예요"],
        ] as const) {
            const greeting = getHomeGreeting(now, 0, locale);
            expect(greeting.weekday, locale).toBe(weekday);
            expect(greeting.salutation, locale).toBe(salutation);
        }
    } finally {
        for (const code of extra) i18n.removeResourceBundle(code, "translation");
    }
});

test("首页问候：账号切换、访客称呼、输入时稳定与重新聚焦后的时间更新", async () => {
    const child = Bun.spawn([process.execPath, "test", "./test/fixtures/home-greeting.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000, stdout: "pipe", stderr: "pipe" });
    const [exitCode, stdout, stderr] = await Promise.all([child.exited, new Response(child.stdout).text(), new Response(child.stderr).text()]);
    expect(exitCode, stdout + stderr).toBe(0);
}, 35000);
