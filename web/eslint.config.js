import babelParser from "@babel/eslint-parser";
import { browserBoundaryRule } from "./scripts/browser-boundary-rule.mjs";

// 这不是风格检查。只锁已经退场的 AntD 用法，防止 Empty / 静态 Modal.confirm 再长回来。
// 用 Babel 解析 TS/TSX：typescript-eslint 8 在 TypeScript 7 上会直接拒绝启动。
const emptyMessage = "列表和面板空态用 @/components/ui/product/empty-state 的 EmptyState，不要再引入 antd Empty。";
const confirmMessage = "命令式确认必须走 App.useApp().modal.confirm，静态 Modal.confirm 拿不到主题和 App 上下文。";
const eventSourceMessage = "禁止裸 new EventSource：SSE 订阅统一走 @/services/event-bus 门面的 createSSETransport（建连 / 退避 / 游标续传只在 transport 层）。";
const webSocketMessage = "禁止裸 new WebSocket：WS 订阅统一走 @/services/event-bus 门面的 createWSTransport 或 createEventBusClient；仅 event-bus transport 例外。";
const eventBusInternalImportMessage = "禁止越层 import event-bus 内部模块：业务代码只能从 @/services/event-bus 组合门面导入；transport / parser / constants 的内部路径只供 event-bus 自身使用。";
const sseFetchMessage = "禁止在 event-bus 之外裸发 Accept: text/event-stream 的 fetch：改走 @/services/event-bus 门面的 createSSETransport；上游 AI 模型 API 透传与既有 SSE 消费点为白名单。";

// flat config 里后一个配置块会整体覆盖同名规则，所以每块的 no-restricted-syntax
// 都必须带上原有 Modal.confirm 选择器，不能只写新增选择器。
const modalRule = { selector: "CallExpression[callee.object.name='Modal'][callee.property.name='confirm']", message: confirmMessage };
const eventSourceRule = { selector: "NewExpression[callee.name='EventSource']", message: eventSourceMessage };
const webSocketRule = { selector: "NewExpression[callee.name='WebSocket']", message: webSocketMessage };
const sseFetchRule = { selector: "Property[key.name='Accept'][value.value='text/event-stream']", message: sseFetchMessage };

// 源码里还有 react-hooks/exhaustive-deps 的 disable 注释。本闸门不启用 hooks 规则，
// 只挂一个空规则，避免 ESLint 把未知规则名当成错误。
const commentCompatPlugin = {
    rules: {
        "exhaustive-deps": {
            meta: { type: "problem" },
            create() {
                return {};
            },
        },
    },
};

export default [
    {
        ignores: ["dist/**", "node_modules/**", "coverage/**"],
    },
    {
        files: ["src/**/*.{ts,tsx}", "test/**/*.{ts,tsx,mjs}"],
        plugins: {
            "react-hooks": commentCompatPlugin,
            "browser-boundary": { rules: { transports: browserBoundaryRule } },
        },
        linterOptions: {
            reportUnusedDisableDirectives: "off",
        },
        languageOptions: {
            parser: babelParser,
            parserOptions: {
                requireConfigFile: false,
                sourceType: "module",
                babelOptions: {
                    babelrc: false,
                    configFile: false,
                    presets: [["@babel/preset-typescript", { allExtensions: true, isTSX: true, allowDeclareFields: true }]],
                },
            },
        },
        rules: {
            "browser-boundary/transports": "error",
            "no-restricted-imports": [
                "error",
                {
                    paths: [
                        { name: "antd", importNames: ["Empty"], message: emptyMessage },
                        { name: "antd/es/empty", message: emptyMessage },
                        { name: "antd/lib/empty", message: emptyMessage },
                    ],
                },
            ],
            "no-restricted-syntax": ["error", modalRule],
        },
    },
    {
        // 门面守卫（§5.2）：event-bus 内部路径只允许 event-bus 自身 import。
        // 测试仍可直连内部模块做分层契约验证，因此本块只扫 src 业务代码。
        files: ["src/**/*.{ts,tsx}"],
        ignores: ["src/services/event-bus/**"],
        rules: {
            "no-restricted-imports": [
                "error",
                {
                    paths: [
                        { name: "antd", importNames: ["Empty"], message: emptyMessage },
                        { name: "antd/es/empty", message: emptyMessage },
                        { name: "antd/lib/empty", message: emptyMessage },
                    ],
                    patterns: [
                        {
                            group: ["@/services/event-bus/*", "*/services/event-bus/*", "**/services/event-bus/*"],
                            message: eventBusInternalImportMessage,
                        },
                    ],
                },
            ],
        },
    },
    {
        // 双端守卫（§8）：SSE/WS 建连只允许发生在 event-bus transport。
        // 其余 4 个白名单文件是 Accept 透传 / 消费点，下块单独恢复 EventSource/WebSocket 守卫。
        files: ["src/**/*.{ts,tsx}"],
        ignores: [
            "src/services/event-bus/**",
            "src/services/api/image-streaming.ts",
            "src/services/api/agent.ts",
            "src/services/api/task-center.ts",
            "src/sdk/agent/client.ts",
        ],
        rules: {
            "no-restricted-syntax": ["error", modalRule, eventSourceRule, webSocketRule, sseFetchRule],
        },
    },
    {
        // Accept: text/event-stream 对这些文件是合法透传/消费，只恢复建连守卫。
        files: [
            "src/services/api/image-streaming.ts",
            "src/services/api/agent.ts",
            "src/services/api/task-center.ts",
            "src/sdk/agent/client.ts",
        ],
        rules: {
            "no-restricted-syntax": ["error", modalRule, eventSourceRule, webSocketRule],
        },
    },
];
