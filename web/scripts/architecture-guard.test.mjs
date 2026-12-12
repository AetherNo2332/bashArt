import test from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { BASELINE_VERSION, analyzeSource, baselinePathFor, compareBaselines, extractImports, formatStaleBaseline, formatViolation, loadBaseline, parseBaseline, resolveImportTarget, scanProject, stripComments } from "./architecture-guard.mjs";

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

test("lib/services -> stores 命中，type-only 与相对路径均计入", () => {
    const violations = violationsFor({
        "src/lib/a.ts": 'import type { X } from "@/stores/x";\nimport { Y } from "../stores/y";\n',
        "src/services/deep/s.ts": 'const lazy = import("../../stores/z");\nexport type { T } from "@/stores/t";\n',
        "src/stores/x.ts": "export type X = 1;\n",
        "src/stores/y.ts": "export const Y = 1;\n",
        "src/stores/z.ts": "export const Z = 1;\n",
        "src/stores/t.ts": "export type T = 1;\n",
    });
    assert.deepEqual(pairs(violations), ["src/lib/a.ts:1:lib->stores:@/stores/x", "src/lib/a.ts:2:lib->stores:../stores/y", "src/services/deep/s.ts:1:services->stores:../../stores/z", "src/services/deep/s.ts:2:services->stores:@/stores/t"]);
});

test("baseline 登记项放行，未登记的新增项报错", () => {
    const source = 'import type { X } from "@/stores/x";\nimport { New } from "@/stores/new";\n';
    const files = {
        "src/lib/a.ts": source,
        "scripts/architecture-baseline.json": JSON.stringify({
            version: BASELINE_VERSION,
            allowances: [{ id: "src/lib/a.ts:@/stores/x", max: 1, reason: "存量冻结" }],
        }),
    };
    const result = withProject(files, (options) => {
        const baseline = loadBaseline(baselinePathFor(options.webRoot));
        const direct = analyzeSource(source, path.join(options.srcRoot, "lib/a.ts"), { ...options, baseline });
        assert.deepEqual(
            direct.map((v) => v.specifier),
            ["@/stores/new"],
        );
        return scanProject(options);
    });
    assert.equal(result.baselineCount, 1);
    assert.equal(result.allowedCount, 1);
    assert.deepEqual(result.staleBaseline, []);
    assert.deepEqual(pairs(result.violations), ["src/lib/a.ts:2:lib->stores:@/stores/new"]);
});

test("baseline 中已消失的违规被判为陈旧条目，提示清理后才会通过", () => {
    const result = withProject(
        {
            "src/lib/a.ts": 'import type { X } from "@/stores/x";\n',
            "src/lib/clean.ts": "export const ok = true;\n",
            "scripts/architecture-baseline.json": JSON.stringify({
                version: BASELINE_VERSION,
                allowances: [
                    { id: "src/lib/a.ts:@/stores/x", max: 1, reason: "仍在" },
                    { id: "src/lib/clean.ts:@/stores/gone", max: 1, reason: "已消失" },
                ],
            }),
        },
        (options) => scanProject(options),
    );
    assert.deepEqual(result.violations, []);
    assert.equal(result.allowedCount, 1);
    assert.deepEqual(
        result.staleBaseline.map((row) => row.id),
        ["src/lib/clean.ts:@/stores/gone"],
    );
    assert.match(formatStaleBaseline(result.staleBaseline[0]), /请从 architecture-baseline\.json 删除本条/);
});

test("baseline 校验拒绝通配、重复条目、空原因与非正额度；缺省文件视为空基线", () => {
    const invalidBodies = [
        { version: BASELINE_VERSION, allowances: [{ id: "src/lib/*:@/stores/x", max: 1, reason: "通配" }] },
        {
            version: BASELINE_VERSION,
            allowances: [
                { id: "src/lib/a.ts:@/stores/x", max: 1, reason: "一" },
                { id: "src/lib/a.ts:@/stores/x", max: 1, reason: "二" },
            ],
        },
        { version: BASELINE_VERSION, allowances: [{ id: "src/lib/a.ts:@/stores/x", max: 1, reason: "  " }] },
        { version: BASELINE_VERSION, allowances: [{ id: "src/lib/a.ts:@/stores/x", max: 0, reason: "零额度" }] },
        { version: BASELINE_VERSION, allowances: [{ id: "src/lib/a.ts:@/stores/x", reason: "缺 max" }] },
        // 工作区基线不再接受 version=1（行号 ID）：格式迁移必须显式完成。
        { version: 1, allowances: [{ id: "src/lib/a.ts:1:@/stores/x", reason: "旧格式" }] },
    ];
    for (const body of invalidBodies) {
        withProject({ "scripts/architecture-baseline.json": JSON.stringify(body) }, ({ webRoot }) => {
            assert.throws(() => loadBaseline(baselinePathFor(webRoot)), /无效或重复条目|必须包含 version=2/);
        });
    }
    withProject({}, ({ webRoot }) => {
        assert.deepEqual(loadBaseline(baselinePathFor(webRoot)), { version: BASELINE_VERSION, allowances: [] });
    });
});

test("compareBaselines 只允许下调或删除：新增键与放宽额度都拒绝", () => {
    const previous = {
        version: BASELINE_VERSION,
        allowances: [
            { id: "a", max: 2, reason: "r" },
            { id: "b", max: 1, reason: "r" },
        ],
    };
    assert.deepEqual(compareBaselines(previous, { version: BASELINE_VERSION, allowances: [{ id: "a", max: 2, reason: "r" }] }), []);
    assert.deepEqual(compareBaselines(previous, { version: BASELINE_VERSION, allowances: [{ id: "a", max: 1, reason: "r" }] }), []);
    assert.deepEqual(
        compareBaselines(previous, { version: BASELINE_VERSION, allowances: [{ id: "a", max: 3, reason: "r" }] }).map((row) => [row.id, row.previous, row.max]),
        [["a", 2, 3]],
    );
    assert.deepEqual(
        compareBaselines(previous, {
            version: BASELINE_VERSION,
            allowances: [
                { id: "a", max: 2, reason: "r" },
                { id: "c", max: 1, reason: "r" },
            ],
        }).map((row) => row.id),
        ["c"],
    );
});

test("行号平移不影响身份：上方插行后额度仍然成立，不产生陈旧条目", () => {
    const base = {
        version: BASELINE_VERSION,
        allowances: [{ id: "src/lib/a.ts:@/stores/x", max: 1, reason: "存量冻结" }],
    };
    const shifted = 'import { Y } from "@/lib/y";\nimport type { Z } from "@/lib/z";\nimport type { X } from "@/stores/x";\n';
    const result = withProject(
        {
            "src/lib/a.ts": shifted,
            "scripts/architecture-baseline.json": JSON.stringify(base),
        },
        (options) => scanProject(options),
    );
    assert.deepEqual(result.violations, []);
    assert.deepEqual(result.staleBaseline, []);
    assert.equal(result.allowedCount, 1);
});

test("同文件同 specifier 超出额度才失败，额度内的多次 import 都放行", () => {
    const files = {
        "src/lib/a.ts": 'import type { X } from "@/stores/x";\nimport { useX } from "@/stores/x";\nimport { useX2 } from "@/stores/x";\n',
        "scripts/architecture-baseline.json": JSON.stringify({
            version: BASELINE_VERSION,
            allowances: [{ id: "src/lib/a.ts:@/stores/x", max: 2, reason: "存量两次" }],
        }),
    };
    const result = withProject(files, (options) => scanProject(options));
    assert.deepEqual(
        result.violations.map((v) => v.line),
        [3],
    );
    assert.deepEqual(result.staleBaseline, []);
});

test("额度未用满判为陈旧并提示下调，而不是要求删除整条", () => {
    const result = withProject(
        {
            "src/lib/a.ts": 'import type { X } from "@/stores/x";\n',
            "scripts/architecture-baseline.json": JSON.stringify({
                version: BASELINE_VERSION,
                allowances: [{ id: "src/lib/a.ts:@/stores/x", max: 2, reason: "改善后未收紧" }],
            }),
        },
        (options) => scanProject(options),
    );
    assert.deepEqual(result.violations, []);
    assert.deepEqual(
        result.staleBaseline.map((row) => [row.id, row.max, row.actual]),
        [["src/lib/a.ts:@/stores/x", 2, 1]],
    );
    assert.match(formatStaleBaseline(result.staleBaseline[0]), /把 max 下调到 1/);
});

test("version=1 行号基线读入时按 file:specifier 还原额度，格式迁移不产生棘轮缺口", () => {
    const legacyBody = JSON.stringify({
        version: 1,
        allowances: [
            { id: "src/lib/a.ts:2:@/stores/x", reason: "旧一" },
            { id: "src/lib/a.ts:3:@/stores/x", reason: "旧二" },
            { id: "src/lib/b.ts:9:@/stores/y", reason: "旧三" },
        ],
    });
    const legacy = parseBaseline(legacyBody, "legacy", { allowLegacy: true });
    assert.deepEqual(
        legacy.allowances.map((row) => [row.id, row.max]),
        [
            ["src/lib/a.ts:@/stores/x", 2],
            ["src/lib/b.ts:@/stores/y", 1],
        ],
    );
    // 迁移后的当前格式额度与旧格式等价 → 不报放宽。
    assert.deepEqual(compareBaselines(legacy, { version: BASELINE_VERSION, allowances: legacy.allowances }), []);
    // 未显式允许旧格式时拒绝，避免把行号身份带进工作区基线。
    assert.throws(() => parseBaseline(legacyBody, "legacy"), /必须包含 version=2/);
});
