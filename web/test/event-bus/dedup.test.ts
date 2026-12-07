import { describe, expect, test } from "bun:test";
import { DedupWindow } from "@/lib/event-bus/dedup";

describe("event-bus DedupWindow", () => {
    test("首次通过，重复抑制", () => {
        const window = new DedupWindow();
        expect(window.accept("a")).toBe(true);
        expect(window.accept("a")).toBe(false);
        expect(window.accept("b")).toBe(true);
        expect(window.size).toBe(2);
    });

    test("空 id 始终通过且不占容量", () => {
        const window = new DedupWindow(2);
        expect(window.accept("")).toBe(true);
        expect(window.accept("")).toBe(true);
        expect(window.size).toBe(0);
        window.accept("a");
        window.accept("b");
        expect(window.accept("")).toBe(true);
        expect(window.size).toBe(2);
    });

    test("容量满后按 FIFO 驱逐，旧 key 可再次通过", () => {
        const window = new DedupWindow(2);
        expect(window.accept("a")).toBe(true);
        expect(window.accept("b")).toBe(true);
        expect(window.accept("c")).toBe(true);
        expect(window.size).toBe(2);
        expect(window.accept("a")).toBe(true);
        expect(window.accept("b")).toBe(true);
    });

    test("clear 清空窗口", () => {
        const window = new DedupWindow(4);
        window.accept("a");
        window.clear();
        expect(window.size).toBe(0);
        expect(window.accept("a")).toBe(true);
    });

    test("默认容量为 1024", () => {
        const window = new DedupWindow();
        for (let index = 0; index < 1024; index += 1) window.accept(`id-${index}`);
        expect(window.size).toBe(1024);
        expect(window.accept("id-0")).toBe(false);
        expect(window.accept("id-1024")).toBe(true);
        expect(window.size).toBe(1024);
        expect(window.accept("id-0")).toBe(true);
    });
});
