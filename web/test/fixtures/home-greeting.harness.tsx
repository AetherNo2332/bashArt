import { afterAll, afterEach, expect, setSystemTime, test } from "bun:test";
import { Window } from "happy-dom";
import { I18nextProvider } from "react-i18next";
import { ensureLocaleResources, i18n } from "../../src/i18n";
import { SUPPORTED_LOCALES } from "../../src/i18n/locales";
import { HomeGreeting } from "../../src/pages/create/home-greeting";
import { useLocaleStore } from "../../src/stores/use-locale-store";
import { useUserStore, type LocalUser } from "../../src/stores/use-user-store";

const dom = new Window({ url: "http://localhost/" });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({ window: dom, document: dom.document, navigator: dom.navigator, HTMLElement: dom.HTMLElement, Element: dom.Element, Node: dom.Node, IS_REACT_ACT_ENVIRONMENT: true })) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const originalUser = useUserStore.getState().user;
const host = document.createElement("div");
document.body.append(host);
let root = createRoot(host);
const user: LocalUser = { id: "greeting-user", username: "camera-poet", displayName: " 镜头诗人 ", role: "user", status: "active" };

afterEach(async () => {
    await act(async () => root.unmount());
    useUserStore.setState({ user: originalUser });
    useLocaleStore.getState().setLocale("zh-CN");
    setSystemTime();
    host.replaceChildren();
    root = createRoot(host);
});

afterAll(async () => {
    await act(async () => root.unmount());
    dom.happyDOM.abort();
    for (const [key, descriptor] of originals) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else Reflect.deleteProperty(globalThis, key);
    }
});

test("昵称、用户名回退和退出登录随当前账号更新", async () => {
    await act(async () => {
        useUserStore.setState({ user });
        root.render(<HomeGreeting />);
    });
    const name = () => host.querySelector(".v0-home-greeting-name")?.textContent;
    expect(name()).toBe("镜头诗人");
    expect(host.querySelectorAll("h1")).toHaveLength(1);
    expect(host.querySelector("p")).toBeNull();
    await act(async () => useUserStore.setState({ user: { ...user, displayName: "  " } }));
    expect(name()).toBe("camera-poet");
    await act(async () => useUserStore.setState({ user: null }));
    expect(name()).toBe("朋友");
    expect(host.textContent).not.toContain("镜头诗人");
});

test("父级输入重渲染时文案稳定，跨时段或跨天后重新聚焦会更新问候", async () => {
    setSystemTime(new Date(2026, 11, 4, 17, 59));
    await act(async () => root.render(<HomeGreeting />));
    const initial = host.textContent;
    await act(async () => root.render(<HomeGreeting />));
    expect(host.textContent).toBe(initial);
    setSystemTime(new Date(2026, 11, 5, 8));
    await act(async () => window.dispatchEvent(new dom.Event("focus")));
    expect(host.querySelector("h1")?.textContent).toMatch(/早安|早上好/);
    expect(host.querySelector("h1")?.textContent).toContain("周六");
    expect(host.querySelector("p")).toBeNull();
});

test("六语言切换实时更新星期和访客称呼，姓名始终是单独的安全文本节点", async () => {
    setSystemTime(new Date(2026, 11, 4, 15));
    await act(async () => {
        useUserStore.setState({ user: { ...user, displayName: 'Lin <b>镜头</b> & "光"' } });
        root.render(
            <I18nextProvider i18n={i18n}>
                <HomeGreeting />
            </I18nextProvider>,
        );
    });
    for (const { code } of SUPPORTED_LOCALES) {
        await ensureLocaleResources(code);
        await act(async () => useLocaleStore.getState().setLocale(code));
        const title = host.querySelector("h1");
        expect(host.querySelectorAll("h1")).toHaveLength(1);
        expect(host.querySelector("p")).toBeNull();
        expect(title?.textContent).toContain(new Intl.DateTimeFormat(code, { weekday: code === "zh-CN" ? "short" : "long" }).format(new Date()));
        expect(host.querySelector(".v0-home-greeting-name")?.textContent).toBe('Lin <b>镜头</b> & "光"');
        expect(title?.textContent).not.toMatch(/home\.greeting|{{|<name/);
        expect(host.querySelector("b")).toBeNull();
        await act(async () => useUserStore.setState({ user: null }));
        expect(host.querySelector(".v0-home-greeting-name")?.textContent).toBe(i18n.t("home.greeting.guest"));
        await act(async () => useUserStore.setState({ user: { ...user, displayName: 'Lin <b>镜头</b> & "光"' } }));
    }
});
