import { describe, expect, test } from "bun:test";

import { isGuestWorkspacePath } from "../src/lib/guest-workspace";

describe("guest workspace route access", () => {
    test("allows only the public creation workspace routes", () => {
        // "/" 现在是公开的 Studio 落地页，不再属于工作区外壳里的游客路由。
        expect(isGuestWorkspacePath("/")).toBe(false);
        expect(isGuestWorkspacePath("/create")).toBe(true);
        expect(isGuestWorkspacePath("/assets")).toBe(false);
        expect(isGuestWorkspacePath("/admin")).toBe(false);
        expect(isGuestWorkspacePath("/create/anything")).toBe(false);
    });
});
