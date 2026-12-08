import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const browserBoundaryBaselinePath = new URL("./browser-boundary-baseline.json", import.meta.url);
const baseline = JSON.parse(readFileSync(browserBoundaryBaselinePath, "utf8"));
const root = fileURLToPath(new URL("../", import.meta.url));

const messages = {
    EventSource: "请使用 services/event-bus 的 createSSETransport。",
    WebSocket: "请使用 services/event-bus 的 createWSTransport。",
    sseAccept: "请在 services/event-bus 内发起 SSE 请求。",
    uploadResourceFile: "请通过媒体服务的统一上传入口写入资源。",
    getResourceBlob: "请通过资源 Blob 缓存读取媒体。",
};

const mediaNames = new Set(["uploadResourceFile", "getResourceBlob"]);

function token(node) {
    return node?.type === "Identifier" ? node.name : node?.value;
}

function isAccept(node) {
    return token(node)?.toString().toLowerCase() === "accept";
}

function isSSE(node) {
    return token(node) === "text/event-stream";
}

export const browserBoundaryRule = {
    meta: { type: "problem", schema: [] },
    create(context) {
        const file = path.relative(root, context.filename).split(path.sep).join("/");
        if (!file.startsWith("src/") || /[._](test|spec)\.[cm]?[jt]sx?$/.test(file)) return {};
        const transportOwner = file.startsWith("src/services/event-bus/");
        const uses = new Map();
        const reportedTokens = new Set();
        function check(node, name) {
            // Destructuring shorthand and unaliased imports can visit the same source token twice.
            const tokenID = `${name}:${node.range[0]}`;
            if (reportedTokens.has(tokenID)) return;
            reportedTokens.add(tokenID);
            const count = (uses.get(name) ?? 0) + 1;
            uses.set(name, count);
            if (count > (baseline[name][file] ?? 0)) context.report({ node, message: messages[name] });
        }
        return {
            Identifier(node) {
                if (mediaNames.has(node.name)) check(node, node.name);
            },
            Literal(node) {
                if (mediaNames.has(node.value) && node.parent.type === "MemberExpression") check(node, node.value);
            },
            NewExpression(node) {
                if (transportOwner) return;
                const name = token(node.callee.property ?? node.callee);
                if (name === "EventSource" || name === "WebSocket") check(node, name);
            },
            Property(node) {
                if (!transportOwner && isAccept(node.key) && isSSE(node.value)) check(node, "sseAccept");
            },
            AssignmentExpression(node) {
                if (!transportOwner && isAccept(node.left.property) && isSSE(node.right)) check(node, "sseAccept");
            },
            CallExpression(node) {
                if (!transportOwner && isAccept(node.arguments[0]) && isSSE(node.arguments[1])) check(node, "sseAccept");
            },
            ArrayExpression(node) {
                if (!transportOwner && isAccept(node.elements[0]) && isSSE(node.elements[1])) check(node, "sseAccept");
            },
        };
    },
};
