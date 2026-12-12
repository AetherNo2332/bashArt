import { ChartColumn, Clapperboard, Code, Columns2, FileText, Globe, Image as ImageIcon, Music2, PanelTop, Palette, Pencil, Settings2, Shapes, Table2, Type, Video, ArrowRightLeft, Blocks } from "lucide-react";

import { NODE_SPECS } from "@/constant/canvas";
import { getDefaultSize, getManifestType } from "@/lib/canvas/capability-manifest";
import { MEDIA_NODE_MIN_SIZE } from "@/lib/canvas/canvas-node-size";
import { CanvasNodeType, type CanvasGenerationMode, type CanvasNodeData } from "@/types/canvas";

import type { CanvasNodeDefinition, CanvasNodeInputKind } from "../node-definition";
import { registerNodeDefinitions } from "../node-registry";

/** 非媒体节点的拉伸下限 */
const DEFAULT_MIN_SIZE = { width: 220, height: 160 } as const;

/**
 * 能力数据（尺寸 / inputKind / generationMode / acceptsInputKind / maxInputCount）来自
 * canvas-capability.generated.json；这里只保留前端协议能表达的子集与 UI 专有字段。
 * manifest 暂缺字段：text/script 的客户端文本生成模式、config 的 metadata 派生模式、
 * shortplay-asset 的图片素材计数口径——保留 trait 兜底，待 B1 扩展。
 */
// 前端 CanvasNodeInputKind 值域比 manifest.inputKind 窄：manifest 还有 character、
// shortplay-asset 与空串。窄值域本身是有意的（计数只看媒体类别），但回落不能静默——
// 静默会让「manifest 新增了输入类别、前端没跟上」永远不被发现。
const FRONTEND_INPUT_KINDS = new Set<string>(["image", "video", "audio", "text"]);
const FRONTEND_GENERATION_MODES = new Set<string>(["text", "image", "video", "audio"]);

/**
 * manifest 有、前端值域故意不收的输入类别：回落为 trait 声明是设计决定，不是漂移。
 *
 * character 是 variant 条目，shortplay-asset 由短剧投送注入且按图片计——
 * 两者都在 trait 里写了自己的 inputKind，落到图片/角色口径是正确的。
 */
const INTENTIONAL_INPUT_KIND_FALLBACKS = new Set<string>(["character", "shortplay-asset"]);

/** 声明值超出前端值域时回落；已知有意的类别静默，未知类别告警后回落。 */
function fallbackWithNotice(kind: string, fallback: CanvasNodeInputKind | undefined): CanvasNodeInputKind | undefined {
    if (!INTENTIONAL_INPUT_KIND_FALLBACKS.has(kind)) {
        console.warn(`[canvas] manifest inputKind「${kind}」超出前端值域，已回落为 ${fallback ?? "未计数"}；如需按新类别计数，请扩展 CanvasNodeInputKind`);
    }
    return fallback;
}

function traitValue<K extends keyof CanvasNodeDefinition>(trait: unknown, key: K): CanvasNodeDefinition[K] | undefined {
    return (trait as Partial<CanvasNodeDefinition>)[key];
}

function manifestInputKind(kind: string | undefined, fallback: CanvasNodeInputKind | undefined): CanvasNodeInputKind | undefined {
    if (!kind) return fallback;
    return FRONTEND_INPUT_KINDS.has(kind) ? (kind as CanvasNodeInputKind) : fallbackWithNotice(kind, fallback);
}

function manifestGenerationMode(mode: string | undefined, fallback: CanvasNodeDefinition["generationMode"]): CanvasNodeDefinition["generationMode"] {
    return mode && FRONTEND_GENERATION_MODES.has(mode) ? () => mode as CanvasGenerationMode : fallback;
}

function manifestAcceptedInputKinds(kinds: string[] | undefined, fallback: CanvasNodeDefinition["acceptsInputKind"]): CanvasNodeDefinition["acceptsInputKind"] {
    if (!kinds) return fallback;
    const accepted = kinds.filter((kind): kind is CanvasNodeInputKind => FRONTEND_INPUT_KINDS.has(kind));
    for (const kind of kinds) if (!FRONTEND_INPUT_KINDS.has(kind)) fallbackWithNotice(kind, fallback as CanvasNodeInputKind | undefined);
    if (!accepted.length) return fallback;
    return !Array.isArray(fallback) && fallback !== undefined && accepted.length === 1 ? accepted[0] : accepted;
}

/**
 * 每种内置节点的自有特征。
 *
 * 尺寸来自 capability manifest 生成物；默认标题与初始 metadata 数据源是 constant/canvas.ts
 * 的 NODE_SPECS，下方装配时统一读取。能力字段（inputKind/generationMode 等）同样从 manifest 派生。
 *
 * 内置节点保持集中定义；第三方节点通过同一 registry 以命名空间 ID 动态注册。
 */
const BUILTIN_NODE_TRAITS = {
    [CanvasNodeType.Image]: {
        icon: <ImageIcon />,
        minSize: MEDIA_NODE_MIN_SIZE,
        keepAspectRatio: (node: CanvasNodeData) => !node.metadata?.freeResize,
        showInCreateMenu: true,
        resourceKind: (node: CanvasNodeData) => (node.metadata?.content || node.metadata?.storageKey ? "image" : null),
        generationMode: () => "image",
        inputKind: "image",
    },
    [CanvasNodeType.Text]: {
        icon: <Type />,
        minSize: DEFAULT_MIN_SIZE,
        showInCreateMenu: true,
        resourceKind: (node: CanvasNodeData) => (node.metadata?.content || node.metadata?.prompt ? "text" : null),
        generationMode: () => "text",
        inputKind: "text",
    },
    [CanvasNodeType.Drawing]: {
        icon: <Pencil />,
        minSize: DEFAULT_MIN_SIZE,
        showInCreateMenu: true,
        // 绘图产出的是图像，所以作为素材与输入都按图片计。
        resourceKind: (node: CanvasNodeData) => (node.metadata?.drawingId ? "image" : null),
        inputKind: "image",
    },
    [CanvasNodeType.Submap]: {
        icon: <PanelTop />,
        minSize: { width: 640, height: 260 },
        showInCreateMenu: true,
        showOutputConnection: false,
    },
    [CanvasNodeType.Script]: {
        icon: <Clapperboard />,
        // 分镜脚本的表格布局需要更宽的下限；高度仍由内容动态撑开（见 canvas-node.tsx）。
        minSize: { width: 800, height: DEFAULT_MIN_SIZE.height },
        showInCreateMenu: true,
        generationMode: () => "text",
        inputKind: "text",
    },
    [CanvasNodeType.Skill]: {
        icon: <Blocks />,
        minSize: DEFAULT_MIN_SIZE,
        // 技能节点由技能库插入，不占创建菜单格位。
        showInCreateMenu: false,
        // 技能注入的是提示词文本，故按文本素材计。
        resourceKind: (node: CanvasNodeData) => (node.metadata?.skillSnapshot || node.metadata?.content ? "text" : null),
        inputKind: "text",
    },
    [CanvasNodeType.Config]: {
        icon: <Settings2 />,
        minSize: DEFAULT_MIN_SIZE,
        // 生成配置由连线时自动创建。
        showInCreateMenu: false,
        // 生成模式由用户在配置节点上选择，缺省按图片。
        generationMode: (node: CanvasNodeData) => node.metadata?.generationMode || "image",
        // 不设 inputKind：配置节点本身不是参考素材，不参与容量计数。
    },
    [CanvasNodeType.Video]: {
        icon: <Video />,
        minSize: MEDIA_NODE_MIN_SIZE,
        keepAspectRatio: () => true,
        showInCreateMenu: true,
        resourceKind: (node: CanvasNodeData) => (node.metadata?.content || node.metadata?.storageKey ? "video" : null),
        generationMode: () => "video",
        inputKind: "video",
    },
    [CanvasNodeType.Audio]: {
        icon: <Music2 />,
        minSize: DEFAULT_MIN_SIZE,
        showInCreateMenu: true,
        resourceKind: (node: CanvasNodeData) => (node.metadata?.content || node.metadata?.storageKey ? "audio" : null),
        generationMode: () => "audio",
        inputKind: "audio",
    },
    [CanvasNodeType.Frame]: {
        // 背板在列表里就叫「背板」，不是「背板节点」——显式钉住，避免被 label 派生改写。
        listLabel: "背板",
        icon: <PanelTop />,
        minSize: DEFAULT_MIN_SIZE,
        showInCreateMenu: true,
        // 背板只是视觉容器，既不是素材也不参与计数。
    },
    [CanvasNodeType.Markdown]: {
        icon: <FileText />,
        minSize: DEFAULT_MIN_SIZE,
        showInCreateMenu: true,
        // 渲染的是 Markdown 源码，作为素材与输入都按文本计。
        resourceKind: (node: CanvasNodeData) => (node.metadata?.content ? "text" : null),
        inputKind: "text",
        // 不设 generationMode：它是展示节点，自身不发起生成。
    },
    [CanvasNodeType.Svg]: {
        icon: <Shapes />,
        minSize: DEFAULT_MIN_SIZE,
        showInCreateMenu: true,
        // 内容是 SVG 源码，按文本素材计；渲染成图但不产出图片资源。
        resourceKind: (node: CanvasNodeData) => (node.metadata?.content ? "text" : null),
        inputKind: "text",
    },
    [CanvasNodeType.Html]: {
        icon: <Code />,
        minSize: DEFAULT_MIN_SIZE,
        showInCreateMenu: true,
        resourceKind: (node: CanvasNodeData) => (node.metadata?.content ? "text" : null),
        inputKind: "text",
    },
    [CanvasNodeType.Panorama]: {
        icon: <Globe />,
        minSize: MEDIA_NODE_MIN_SIZE,
        showInCreateMenu: true,
        // 查看器：消费上游图片，自身不作为素材被引用，故不设 resourceKind。
        inputKind: "image",
    },
    [CanvasNodeType.Compare]: {
        icon: <Columns2 />,
        minSize: MEDIA_NODE_MIN_SIZE,
        showInCreateMenu: true,
        // 只看不产出：消费两张上游图片，自身不作为素材。
        inputKind: "image",
    },
    [CanvasNodeType.Chart]: {
        icon: <ChartColumn />,
        minSize: DEFAULT_MIN_SIZE,
        showInCreateMenu: true,
        inputKind: "text",
    },
    [CanvasNodeType.BatchTable]: { icon: <Table2 />, minSize: { width: 1080, height: 420 }, showInCreateMenu: true, acceptsInputKind: "image", inputKind: "text", resourceKind: () => null },
    [CanvasNodeType.MediaConversion]: {
        icon: <ArrowRightLeft />,
        minSize: { width: 400, height: 360 },
        showInCreateMenu: true,
        resourceKind: (node: CanvasNodeData) => {
            const c = node.metadata?.mediaConversion;
            return c?.status === "completed" && c.resultStorageKey ? (c.outputKind === "video" ? "video" : "image") : null;
        },
        acceptsInputKind: ["image", "video"],
        maxInputCount: 1,
        inputKind: "image",
    },
    [CanvasNodeType.ShortplayAsset]: {
        icon: <ImageIcon />,
        minSize: DEFAULT_MIN_SIZE,
        // 资产卡由短剧详情页的「投送」或提取后注入落进集画布，不占创建菜单格位。
        showInCreateMenu: false,
        // 只有拿到生效参考图的卡才作为图片素材参与生成输入。
        resourceKind: (node: CanvasNodeData) => (node.metadata?.storageKey ? "image" : null),
        inputKind: "image",
    },
    [CanvasNodeType.ColorGrade]: {
        icon: <Palette />,
        minSize: MEDIA_NODE_MIN_SIZE,
        showInCreateMenu: true,
        // 无条件返回 image：它的图来自上游而不是自身 metadata，用「有没有 content」判断
        // 会让它永远不被当成素材、从而进不了生成输入。没有上游时由
        // readReferenceImage 返回 null 跳过，不需要在这里提前判空。
        resourceKind: () => "image",
        inputKind: "image",
    },
} satisfies Record<string, Omit<CanvasNodeDefinition, "type" | "label" | "defaultTitle" | "defaultSize" | "defaultMetadata">>;

export const BUILTIN_NODE_DEFINITIONS: CanvasNodeDefinition[] = (Object.keys(BUILTIN_NODE_TRAITS) as CanvasNodeType[]).map((type) => {
    const spec = NODE_SPECS[type];
    const trait = BUILTIN_NODE_TRAITS[type];
    const capability = getManifestType(type);
    if (!capability) throw new Error(`capability manifest 缺少内置节点类型：${type}`);
    const traitAccepted = traitValue(trait, "acceptsInputKind");
    const maxInputCount = traitValue(trait, "maxInputCount") !== undefined ? capability.connection.maxInputCount || undefined : undefined;
    return {
        type,
        ...trait,
        // manifest.label 已覆盖所有内置类型；UI 专有显示（图标、颜色、listLabel）仍来自 trait。
        label: capability.label,
        inputKind: manifestInputKind(capability.inputKind, traitValue(trait, "inputKind")),
        generationMode: manifestGenerationMode(capability.generationMode, traitValue(trait, "generationMode")),
        // 只有既有 trait 声明目标容量时才收敛；不给其它类型新增目标限制，避免改变连线校验结果。
        acceptsInputKind: traitAccepted === undefined ? undefined : manifestAcceptedInputKinds(capability.connection.acceptedInputKinds, traitAccepted),
        maxInputCount,
        defaultTitle: spec.title,
        defaultSize: getDefaultSize(type) ?? { width: spec.width, height: spec.height },
        defaultMetadata: spec.metadata,
    } as CanvasNodeDefinition;
});

registerNodeDefinitions(BUILTIN_NODE_DEFINITIONS);
