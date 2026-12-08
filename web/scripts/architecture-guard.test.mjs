import test from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { analyzeSource, extractImports, formatViolation, resolveImportTarget, scanProject, stripComments } from "./architecture-guard.mjs";

function withProject(files, fn) {
    const root = mkdtempSync(path.join(tmpdir(), "web-arch-guard-"));
    try {
        for (const [name, source] of Object.entries(files)) {
            const target = path.join(root, name);
            mkdirSync(path.dirname(target), { recursive: true });
            writeFileSync(target, source, "utf8");
        }
        return fn({ srcRoot: path.join(root, "src"), webRoot: root });
    } finally {
        rmSync(root, { recursive: true, force: true });
    }
}

function violationsFor(files) {
    return withProject(files, (options) => scanProject(options).violations);
}

function pairs(violations) {
    return violations.map((v) => `${v.file}:${v.line}:${v.from}->${v.to}:${v.specifier}`);
}

test("三条规则覆盖所有禁止方向，import type / 动态 import / export from 均计入", () => {
    const violations = violationsFor({
        "src/lib/a.ts": 'import { C } from "@/components/c";\nimport type { P } from "@/pages/p";\nconst lazy = import("@/components/lazy");\nexport { X } from "@/pages/x";\n',
        "src/services/b.ts": 'import { C } from "@/components/c";\nimport type { P } from "@/pages/p";\n',
        "src/components/c.ts": 'import type { P } from "@/pages/p";\n',
    });
    assert.deepEqual(pairs(violations), [
        "src/components/c.ts:1:components->pages:@/pages/p",
        "src/lib/a.ts:1:lib->components:@/components/c",
        "src/lib/a.ts:2:lib->pages:@/pages/p",
        "src/lib/a.ts:3:lib->components:@/components/lazy",
        "src/lib/a.ts:4:lib->pages:@/pages/x",
        "src/services/b.ts:1:services->components:@/components/c",
        "src/services/b.ts:2:services->pages:@/pages/p",
    ]);
});

test("相对路径归一化后无法绕过守卫", () => {
    const violations = violationsFor({
        "src/lib/a.ts": 'import { C } from "../components/c";\nconst p = import("../../src/pages/p");\n',
        "src/services/deep/s.ts": 'import { C } from "../../components/c";\n',
        "src/components/deep/nested/c.ts": 'import { P } from "../../../pages/p";\nconst p = import("../../../../src/pages/q");\n',
    });
    assert.deepEqual(pairs(violations), [
        "src/components/deep/nested/c.ts:1:components->pages:../../../pages/p",
        "src/components/deep/nested/c.ts:2:components->pages:../../../../src/pages/q",
        "src/lib/a.ts:1:lib->components:../components/c",
        "src/lib/a.ts:2:lib->pages:../../src/pages/p",
        "src/services/deep/s.ts:1:services->components:../../components/c",
    ]);
});

test("合法方向与路由入口放行", () => {
    const violations = violationsFor({
        "src/lib/a.ts": 'import { L } from "@/lib/b";\nimport { T } from "@/types/t";\n',
        "src/lib/b.ts": "export const L = 1;\n",
        "src/services/s.ts": 'import { L } from "@/lib/a";\n',
        "src/components/c.ts": 'import { C2 } from "@/components/c2";\nimport { L } from "@/lib/a";\n',
        "src/components/c2.ts": "export const C2 = 1;\n",
        "src/router.tsx": 'import P from "@/pages/home";\n',
        "src/pages/p.tsx": 'import { C } from "@/components/c";\n',
    });
    assert.deepEqual(violations, []);
});

test("i18n、测试文件、node_modules 与 dist 豁免", () => {
    const result = withProject(
        {
            "src/i18n/en.ts": 'import { C } from "@/components/c";\n',
            "src/lib/a.test.ts": 'import { C } from "@/components/c";\n',
            "src/lib/a.spec.tsx": 'import { P } from "@/pages/p";\n',
            "src/lib/node_modules/pkg/x.ts": 'import { C } from "@/components/c";\n',
            "src/components/dist/x.ts": 'import { P } from "@/pages/p";\n',
            "src/lib/clean.ts": "export const ok = true;\n",
        },
        (options) => scanProject(options),
    );
    assert.equal(result.fileCount, 1);
    assert.deepEqual(result.violations, []);
});

test("注释中的 import 文本、裸包与 import.meta 不误报", () => {
    const source = '// import { X } from "@/components/x";\n/* import { Y } from "@/pages/y"; */\nimport react from "react";\nimport { Z } from "@scope/pkg";\nconst url = import.meta.url;\n';
    withProject({ "src/lib/a.ts": source }, ({ srcRoot, webRoot }) => {
        assert.deepEqual(analyzeSource(source, path.join(srcRoot, "lib/a.ts"), { srcRoot, webRoot }), []);
    });
});

test("type-only import 单独命中，多行 import 以关键字所在行报告", () => {
    const source = 'import type { P } from "@/pages/p";\nconst x = 1;\nimport {\n  A,\n} from "@/components/a";\n';
    withProject({ "src/lib/a.ts": source }, ({ srcRoot, webRoot }) => {
        const violations = analyzeSource(source, path.join(srcRoot, "lib/a.ts"), { srcRoot, webRoot });
        assert.deepEqual(
            violations.map((v) => [v.line, v.specifier]),
            [
                [1, "@/pages/p"],
                [3, "@/components/a"],
            ],
        );
    });
});

test("extractImports 识别四种形态且按去重后的顺序返回", () => {
    const source = 'import A from "@/components/a";\nimport type { B } from "@/components/b";\nconst c = import("@/components/c");\nexport { D } from "@/components/d";\nexport * from "@/components/e";\n';
    assert.deepEqual(extractImports(source), [
        { specifier: "@/components/a", line: 1 },
        { specifier: "@/components/b", line: 2 },
        { specifier: "@/components/c", line: 3 },
        { specifier: "@/components/d", line: 4 },
        { specifier: "@/components/e", line: 5 },
    ]);
});

test("stripComments 保留行数和长度", () => {
    const source = '// comment\nimport { A } from "@/lib/a";\n/* block\ncomment */\nconst x = 1;\n';
    const stripped = stripComments(source);
    assert.equal(stripped.length, source.length);
    assert.equal(stripped.split("\n").length, source.split("\n").length);
});

test("resolveImportTarget 忽略裸包与 src 之外落点", () => {
    withProject({ "src/lib/a.ts": "" }, ({ srcRoot, webRoot }) => {
        const file = path.join(srcRoot, "lib/a.ts");
        assert.equal(resolveImportTarget("react", file, { srcRoot }), null);
        assert.equal(resolveImportTarget("@scope/pkg/x", file, { srcRoot }), null);
        assert.equal(resolveImportTarget("../../outside/x", file, { srcRoot }), null);
        assert.equal(resolveImportTarget("@/components/x?raw", file, { srcRoot }).dir, "components");
    });
});

test("违规输出格式为 file:line: 源目录 不得 import 目标目录 — 路径", () => {
    assert.equal(formatViolation({ file: "src/lib/a.ts", line: 6, from: "lib", to: "pages", specifier: "@/pages/x" }), "src/lib/a.ts:6: lib 不得 import pages — @/pages/x");
});
