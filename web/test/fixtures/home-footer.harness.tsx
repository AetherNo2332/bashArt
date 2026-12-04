import { afterAll, afterEach, expect, test } from "bun:test";
import { Window } from "happy-dom";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { i18n } from "../../src/i18n";
import { SUPPORTED_LOCALES } from "../../src/i18n/locales";
import { SiteComplianceFooter } from "../../src/components/layout/site-compliance-footer";
import { HomeFooter } from "../../src/pages/create/home-footer";
import { useAppearanceStore } from "../../src/stores/use-appearance-store";
import { useUserStore } from "../../src/stores/use-user-store";
import { useLocaleStore } from "../../src/stores/use-locale-store";

const dom = new Window({ url: "http://localhost/" });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({ window: dom, document: dom.document, navigator: dom.navigator, HTMLElement: dom.HTMLElement, Element: dom.Element, Node: dom.Node, IS_REACT_ACT_ENVIRONMENT: true })) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const originalAppearance = useAppearanceStore.getState();
const originalUser = useUserStore.getState();
const host = document.createElement("div");
document.body.append(host);
let root = createRoot(host);

afterAll(async () => {
    await act(async () => root.unmount());
    dom.happyDOM.abort();
    for (const [key, descriptor] of originals) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else Reflect.deleteProperty(globalThis, key);
    }
});

afterEach(async () => {
    await act(async () => root.unmount());
    useAppearanceStore.setState(originalAppearance);
    useUserStore.setState(originalUser);
    useLocaleStore.getState().setLocale("zh-CN");
    host.replaceChildren();
    root = createRoot(host);
});

async function renderCompliance(footerCopyright: string, icpFilingNumber = "", icpFilingEnabled = false) {
    await act(async () => {
        useAppearanceStore.setState({ appearance: { ...originalAppearance.appearance, footerCopyright, icpFilingNumber, icpFilingEnabled } });
        root.render(
            <I18nextProvider i18n={i18n}>
                <SiteComplianceFooter variant="home" />
            </I18nextProvider>,
        );
    });
    return host.innerHTML;
}

test("未填写版权和备案时不生成合规栏或占位文案", async () => {
    expect(await renderCompliance("  ", "  ", true)).toBe("");
});

test("版权直接使用外观配置，不按年份、品牌或文案特判", async () => {
    for (const copyright of ["版权所有：自定义工作室", originalAppearance.appearance.footerCopyright]) {
        const html = await renderCompliance(copyright);
        expect(html).toContain(copyright);
        expect(html).not.toContain("beian.miit.gov.cn");
    }
});

test("备案遵循开关和非空配置，链接官方地址且允许单独展示", async () => {
    const number = "蜀ICP备2026000000号-1";
    expect(await renderCompliance("", number, false)).toBe("");
    const html = await renderCompliance("", number, true);
    expect(html).toContain(number);
    expect(html).toContain('href="https://beian.miit.gov.cn/"');
    expect(html).toContain('rel="noopener noreferrer"');
    expect(html).not.toContain("<span>");
    expect(html).not.toContain("<footer");
});

test("首页页尾使用现有功能入口并遵循功能开关", async () => {
    await act(async () => {
        useUserStore.setState({ features: { ...originalUser.features, shortDramaEnabled: false, shortplayEnabled: false, pluginCenterEnabled: false, taskCenterEnabled: false } });
        root.render(
            <I18nextProvider i18n={i18n}>
                <MemoryRouter>
                    <HomeFooter />
                </MemoryRouter>
            </I18nextProvider>,
        );
    });
    const html = host.innerHTML;
    expect(html).toContain('aria-label="站点页尾"');
    expect(html).toContain('href="/canvas"');
    expect(html).toContain('href="/skills"');
    expect(html).toContain('href="/docs"');
    for (const hidden of ["/projects", "/shortplays", "/plugins", "/tasks"]) expect(html).not.toContain(`href="${hidden}"`);
});

test("页尾六语言切换翻译导航，配置的版权原文保留", async () => {
    const copyright = "© 光影 Studio";
    await act(async () => {
        useAppearanceStore.setState({ appearance: { ...originalAppearance.appearance, footerCopyright: copyright } });
        root.render(
            <I18nextProvider i18n={i18n}>
                <MemoryRouter>
                    <HomeFooter />
                </MemoryRouter>
            </I18nextProvider>,
        );
    });
    for (const { code } of SUPPORTED_LOCALES) {
        await act(async () => useLocaleStore.getState().setLocale(code));
        expect(host.querySelector("footer")?.getAttribute("aria-label")).toBe(i18n.t("home.footer.label"));
        expect(host.querySelector('a[href="/canvas"]')?.textContent).toBe(i18n.t("home.nav.canvas"));
        expect(host.querySelector('a[href="/docs"]')?.textContent).toBe(i18n.t("shell.documentation"));
        expect(host.textContent).toContain(copyright);
        expect(host.textContent).not.toMatch(/home\.footer|nav\.tools|shell\.documentation|{{/);
    }
});
