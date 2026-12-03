import { afterAll, afterEach, expect, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/" });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}

const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { PromptInput, PromptInputTextarea } = await import("../src/components/ui/prompt-input");
const host = document.createElement("div");
document.body.append(host);
let root = createRoot(host);

afterEach(async () => {
    await act(async () => root.unmount());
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

test("中文输入法确认选词和 Shift+Enter 均不发送，普通 Enter 只发送一次", async () => {
    let submissions = 0;
    await act(async () => {
        root.render(
            <PromptInput value="雨夜天台" onSubmit={() => submissions++}>
                <PromptInputTextarea aria-label="创作提示词" />
            </PromptInput>,
        );
    });
    const textarea = host.querySelector("textarea")!;
    for (const options of [{ isComposing: true }, { keyCode: 229 }, { shiftKey: true }]) {
        await act(async () => {
            textarea.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true, ...options }));
        });
    }
    expect(submissions).toBe(0);
    await act(async () => {
        textarea.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }));
    });
    expect(submissions).toBe(1);
});

test("选择建议后，输入框显示父级传入的新提示词", async () => {
    const render = (value: string) =>
        root.render(
            <PromptInput value={value} onValueChange={() => {}}>
                <PromptInputTextarea />
            </PromptInput>,
        );
    await act(async () => render(""));
    await act(async () => render("竹林细雨中剑客拔剑"));
    expect(host.querySelector("textarea")?.value).toBe("竹林细雨中剑客拔剑");
});
